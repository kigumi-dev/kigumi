package link

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	buildconfig "kigumi/internal/toolchain/config"
)

type SourceIdentity struct {
	Path   string `json:"path"`
	Digest string `json:"digest"`
}

type SourceToolchain struct {
	Program        string           `json:"program"`
	Family         string           `json:"family"`
	Version        string           `json:"version"`
	Target         string           `json:"target"`
	Search         string           `json:"search"`
	Runtime        string           `json:"runtime,omitempty"`
	CompilerInputs []SourceIdentity `json:"compilerInputs"`
	RuntimeInputs  []SourceIdentity `json:"runtimeInputs,omitempty"`
	RuntimeSearch  []string         `json:"runtimeSearch,omitempty"`
	RuntimeLoader  *SourceIdentity  `json:"runtimeLoader,omitempty"`
}

func SourceLanguage(kind string) string {
	return map[string]string{"cxx": "c++", "objc": "objective-c", "objcxx": "objective-c++"}[kind]
}

func SourceEnvironment(o buildconfig.CompilerOptions, dir string) []string {
	return []string{"PATH=" + strings.Join(o.PathDirs, string(os.PathListSeparator)), "LANG=C", "LC_ALL=C", "TMPDIR=" + dir, "TMP=" + dir, "TEMP=" + dir}
}

func sourceQuery(o buildconfig.CompilerOptions, program string, args ...string) (string, string, error) {
	dir, err := os.MkdirTemp("", "kigumi-source-query-")
	if err != nil {
		return "", "", err
	}
	defer os.RemoveAll(dir)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Dir, cmd.Env = o.Cwd, SourceEnvironment(o, dir)
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		return "", "", fmt.Errorf("system compiler %s %s: %w\n%s", program, strings.Join(args, " "), err, stderr.String())
	}
	return strings.TrimSpace(out.String()), strings.TrimSpace(stderr.String()), nil
}

func sourceIdentity(path string) (SourceIdentity, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return SourceIdentity{}, err
	}
	digest, err := digestFile(resolved)
	return SourceIdentity{resolved, digest}, err
}

func CheckSourceTarget(o buildconfig.CompilerOptions, kind string, t buildconfig.Target) error {
	if !IsHostTarget(o, t) || t.Archive() || o.HostOrAmbient().OS == "windows" {
		return fmt.Errorf("Source %s system compiler support requires the hosted default target; cross targets, bare targets and MSVC are not supported; use a host build or an explicitly built object", kind)
	}
	return nil
}

func ResolveSourceToolchain(o buildconfig.CompilerOptions, compiler, kind, runtime string, t buildconfig.Target, flags []string) (*SourceToolchain, error) {
	if err := CheckSourceTarget(o, kind, t); err != nil {
		return nil, err
	}
	program := compiler
	if !filepath.IsAbs(program) {
		var err error
		program, err = o.LookTool(program)
		if err != nil {
			return nil, fmt.Errorf("Source compiler %q: %w; provide an installed GCC or Clang executable", compiler, err)
		}
	}
	version, _, err := sourceQuery(o, program, "--version")
	if err != nil {
		return nil, err
	}
	family := ""
	switch {
	case strings.Contains(version, "clang"):
		family = "clang"
	case strings.Contains(version, "Free Software Foundation"):
		family = "gcc"
	default:
		return nil, fmt.Errorf("Source compiler %q is not a supported system GCC or Clang driver; select g++ or clang++ rather than zig", compiler)
	}
	if family == "gcc" && runtime == "libc++" {
		return nil, fmt.Errorf("Source compiler %q uses libstdc++; select clang++ for cxx_runtime: \"libc++\"", compiler)
	}
	target, _, err := sourceQuery(o, program, "-dumpmachine")
	if err != nil {
		return nil, err
	}
	if !sourceHostMatches(o.HostOrAmbient(), target) {
		return nil, fmt.Errorf("Source compiler %q targets %q, not the supported host ABI %s/%s; select a matching system compiler", compiler, target, o.HostOrAmbient().OS, o.HostOrAmbient().Arch)
	}
	identity, err := sourceIdentity(program)
	if err != nil {
		return nil, err
	}
	tool := &SourceToolchain{Program: program, Family: family, Version: version, Target: target, Runtime: runtime, CompilerInputs: []SourceIdentity{identity}}
	for _, name := range sourceSubtools(family, kind) {
		path, _, err := sourceQuery(o, program, "-print-prog-name="+name)
		if err != nil {
			return nil, err
		}
		if !filepath.IsAbs(path) {
			path, err = o.LookTool(path)
			if err != nil {
				return nil, fmt.Errorf("Source compiler tool %q: %w", name, err)
			}
		}
		identity, err := sourceIdentity(path)
		if err != nil {
			return nil, err
		}
		tool.CompilerInputs = append(tool.CompilerInputs, identity)
	}
	args := append(tool.LanguageFlags(kind), flags...)
	_, search, err := sourceQuery(o, program, append(args, "-E", "-v", "-")...)
	if err != nil {
		return nil, err
	}
	tool.Search = search
	if family == "gcc" {
		for _, line := range strings.Split(search, "\n") {
			path, ok := strings.CutPrefix(line, "COLLECT_GCC=")
			if !ok || !filepath.IsAbs(path) {
				continue
			}
			driver, err := sourceIdentity(path)
			if err != nil {
				return nil, err
			}
			if driver.Path != identity.Path {
				tool.CompilerInputs = append(tool.CompilerInputs, driver)
			}
		}
	}
	if runtime != "" || kind == "objc" || kind == "objcxx" {
		tool.RuntimeInputs, err = sourceRuntimeInputs(o, tool, kind, flags)
	}
	if err == nil && o.HostOrAmbient().OS == "linux" {
		tool.RuntimeSearch = tool.runtimeSearchPaths()
		tool.RuntimeLoader, err = sourceRuntimeLoader(o, tool, o.HostOrAmbient().Arch)
	}
	return tool, err
}

func sourceHostMatches(host buildconfig.Target, target string) bool {
	arch := strings.Split(target, "-")[0]
	arch = map[string]string{"x86_64": "amd64", "aarch64": "arm64", "arm64": "arm64", "i686": "386", "i386": "386", "riscv64": "riscv64", "arm": "arm"}[arch]
	if arch != host.Arch {
		return false
	}
	switch host.OS {
	case "linux":
		return strings.Contains(target, "linux-gnu")
	case "darwin":
		return strings.Contains(target, "darwin")
	default:
		return false
	}
}

func sourceSubtools(family, kind string) []string {
	if family != "gcc" {
		return nil
	}
	frontend := map[string]string{"cxx": "cc1plus", "objc": "cc1obj", "objcxx": "cc1objplus"}[kind]
	return []string{frontend, "as"}
}

func (s *SourceToolchain) LanguageFlags(kind string) []string {
	args := []string{"-x", SourceLanguage(kind)}
	if s.Family == "clang" && s.Runtime != "" {
		args = append(args, "-stdlib="+s.Runtime)
	}
	return args
}
