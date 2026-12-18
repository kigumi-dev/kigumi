package link

import (
	"debug/elf"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	buildconfig "kigumi/internal/toolchain/config"
)

func sourceRuntimeInputs(o buildconfig.CompilerOptions, tool *SourceToolchain, kind string, flags []string) ([]SourceIdentity, error) {
	var names []string
	if tool.Runtime != "" {
		names = append(names, map[string]string{"libstdc++": "libstdc++.so", "libc++": "libc++.so"}[tool.Runtime])
	}
	if kind == "objc" || kind == "objcxx" {
		names = append(names, "libobjc.so")
	}
	if o.HostOrAmbient().OS == "darwin" {
		for i, name := range names {
			names[i] = strings.TrimSuffix(name, ".so") + ".dylib"
		}
	}
	args := append([]string{}, flags...)
	if tool.Family == "clang" && tool.Runtime != "" {
		args = append(args, "-stdlib="+tool.Runtime)
	}
	seen := map[string]bool{}
	var inputs []SourceIdentity
	var visit func(string, string) error
	visit = func(name, parent string) error {
		path, err := sourceRuntimePath(o, tool.Program, name, parent, args)
		if err != nil {
			return err
		}
		identity, err := sourceIdentity(path)
		if err != nil {
			return err
		}
		if seen[identity.Path] {
			return nil
		}
		seen[identity.Path] = true
		inputs = append(inputs, identity)
		if o.HostOrAmbient().OS != "linux" {
			return nil
		}
		if binary, err := elf.Open(identity.Path); err == nil {
			dependencies, err := binary.ImportedLibraries()
			binary.Close()
			if err != nil {
				return err
			}
			slices.Sort(dependencies)
			for _, dependency := range dependencies {
				if err := visit(dependency, filepath.Dir(identity.Path)); err != nil {
					return err
				}
			}
			return nil
		}
		data, err := os.ReadFile(identity.Path)
		if err != nil {
			return err
		}
		dependencies, err := sourceRuntimeScript(string(data))
		if err != nil {
			return fmt.Errorf("source runtime %s: %w", identity.Path, err)
		}
		for _, dependency := range dependencies {
			if err := visit(dependency, filepath.Dir(identity.Path)); err != nil {
				return err
			}
		}
		return nil
	}
	for _, name := range names {
		if err := visit(name, ""); err != nil {
			return nil, err
		}
	}
	return inputs, nil
}

func sourceRuntimePath(o buildconfig.CompilerOptions, compiler, name, parent string, flags []string) (string, error) {
	if strings.HasPrefix(name, "-l") {
		name = "lib" + name[2:] + ".so"
	}
	var candidates []string
	if filepath.IsAbs(name) {
		candidates = append(candidates, name)
	}
	if parent != "" {
		candidates = append(candidates, filepath.Join(parent, name))
	}
	path, _, err := sourceQuery(o, compiler, append(append([]string{}, flags...), "-print-file-name="+name)...)
	if err != nil {
		return "", err
	}
	if filepath.IsAbs(path) {
		candidates = append(candidates, path)
	}
	sysroot := ""
	for i, flag := range flags {
		if (flag == "--sysroot" || flag == "-isysroot") && i+1 < len(flags) {
			sysroot = flags[i+1]
		}
	}
	host := o.HostOrAmbient()
	for _, dir := range defaultLibraryDirs(host.OS, host.Arch) {
		if sysroot == "" && host.OS != "darwin" {
			continue
		}
		if sysroot != "" {
			dir = filepath.Join(sysroot, dir)
		}
		candidates = append(candidates, filepath.Join(dir, name))
		if host.OS == "darwin" {
			candidates = append(candidates, filepath.Join(dir, strings.TrimSuffix(name, ".dylib")+".tbd"))
		}
	}
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("system compiler %s cannot resolve runtime %q; provide its matching runtime and SDK rather than mixing another compiler's library", compiler, name)
}

func sourceRuntimeScript(text string) ([]string, error) {
	for {
		start := strings.Index(text, "/*")
		if start < 0 {
			break
		}
		end := strings.Index(text[start+2:], "*/")
		if end < 0 {
			return nil, fmt.Errorf("unterminated runtime linker script comment")
		}
		text = text[:start] + text[start+end+4:]
	}
	if !strings.Contains(text, "INPUT") && !strings.Contains(text, "GROUP") {
		return nil, fmt.Errorf("expected a shared library or INPUT/GROUP linker script")
	}
	var dependencies []string
	for _, word := range strings.Fields(strings.NewReplacer("(", " ", ")", " ", ";", " ", ",", " ").Replace(text)) {
		switch word {
		case "INPUT", "GROUP", "AS_NEEDED":
			continue
		}
		if !strings.HasPrefix(word, "-l") && !strings.Contains(word, ".so") {
			return nil, fmt.Errorf("unsupported runtime linker script entry %q", word)
		}
		dependencies = append(dependencies, word)
	}
	if len(dependencies) == 0 {
		return nil, fmt.Errorf("runtime linker script has no library inputs")
	}
	return dependencies, nil
}

func sourceRuntimeLoader(o buildconfig.CompilerOptions, tool *SourceToolchain, arch string) (*SourceIdentity, error) {
	name := map[string]string{
		"amd64":   "ld-linux-x86-64.so.2",
		"arm64":   "ld-linux-aarch64.so.1",
		"386":     "ld-linux.so.2",
		"arm":     "ld-linux-armhf.so.3",
		"riscv64": "ld-linux-riscv64-lp64d.so.1",
		"ppc64le": "ld64.so.2",
		"loong64": "ld-linux-loongarch-lp64d.so.1",
		"s390x":   "ld64.so.1",
	}[arch]
	if name == "" {
		return nil, nil
	}
	path, _, err := sourceQuery(o, tool.Program, "-print-file-name="+name)
	if err != nil {
		return nil, err
	}
	if !filepath.IsAbs(path) {
		return nil, nil
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return nil, nil
	}
	identity, err := sourceIdentity(path)
	if err != nil {
		return nil, err
	}
	return &identity, nil
}

func (s *SourceToolchain) RuntimeLinkInputs() []string {
	var paths []string
	for i, input := range s.RuntimeInputs {
		name := filepath.Base(input.Path)
		if i == 0 || strings.HasPrefix(name, "libstdc++") || strings.HasPrefix(name, "libc++") || strings.HasPrefix(name, "libobjc") || strings.HasPrefix(name, "libgcc_s") || strings.HasPrefix(name, "libunwind") {
			paths = append(paths, input.Path)
		}
	}
	return paths
}

func (s *SourceToolchain) runtimeSearchPaths() []string {
	var paths []string
	for _, input := range s.RuntimeLinkInputs() {
		dir := filepath.Dir(input)
		if !slices.Contains(paths, dir) {
			paths = append(paths, dir)
		}
	}
	return paths
}
