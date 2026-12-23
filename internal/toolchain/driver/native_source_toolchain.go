package driver

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/module"
	"kigumi/internal/toolchain/native/link"
)

func systemSource(kind string) bool { return link.SourceLanguage(kind) != "" }

func (m *Module) systemSourceFlags(input NativeInput, cflags []string, opts BuildOptions) ([]string, error) {
	userFlags, _, err := splitArchiveCFlags(cflags)
	if err != nil {
		return nil, err
	}
	optimization := "-O1"
	if opts.SizeMin {
		optimization = "-Os"
	}
	flags := append([]string{optimization, "-fPIC"}, userFlags...)
	for _, flag := range flags {
		if flag == "-flto" || strings.HasPrefix(flag, "-flto=") || flag == "-static" {
			return nil, fmt.Errorf("Source %s cannot use %s with its system runtime; use ordinary object compilation and dynamic linking", input.Path, flag)
		}
	}
	for _, value := range m.Links {
		if value.FrameworkSearch != "" {
			flags = append(flags, "-F"+value.FrameworkSearch)
		}
	}
	if input.CXXStd != "" {
		flags = append(flags, "-std="+input.CXXStd)
	}
	return flags, nil
}

func (m *Module) finishSystemSources(cflags []string, target buildconfig.Target, opts BuildOptions) error {
	tools := map[string]*link.SourceToolchain{}
	runtime := ""
	runtimeDigest := ""
	for i := range m.NativeInputs {
		input := &m.NativeInputs[i]
		if !systemSource(input.Kind) {
			continue
		}
		if input.CXXRuntime != "" {
			if runtime != "" && input.CXXRuntime != runtime {
				return fmt.Errorf("active C++ Sources mix %s and %s; select one cxx_runtime compatible with the linked libraries", runtime, input.CXXRuntime)
			}
			runtime = input.CXXRuntime
		}
		flags, err := m.systemSourceFlags(*input, cflags, opts)
		if err != nil {
			return err
		}
		key, _ := json.Marshal([]any{input.Compiler, input.Kind, input.CXXRuntime, flags})
		tool := tools[string(key)]
		if tool == nil {
			tool, err = link.ResolveSourceToolchain(m.compiler, input.Compiler, input.Kind, input.CXXRuntime, target, flags)
			if err != nil {
				return fmt.Errorf("Source %q: %w", input.Path, err)
			}
			tools[string(key)] = tool
		}
		if input.CXXRuntime != "" && len(tool.RuntimeInputs) != 0 {
			if runtimeDigest != "" && runtimeDigest != tool.RuntimeInputs[0].Digest {
				return fmt.Errorf("active C++ Sources resolve different runtime libraries; select system compilers sharing the same C++ runtime")
			}
			runtimeDigest = tool.RuntimeInputs[0].Digest
		}
		input.Toolchain = tool
		deps, err := link.SourceDependencies(m.compiler, tool, input.Kind, input.Path, flags)
		if err != nil {
			return err
		}
		input.Inputs = nil
		for _, dependency := range deps {
			input.Inputs = append(input.Inputs, NativeContent{dependency.Path, dependency.Digest})
		}
	}
	return nil
}

func (m *Module) systemRuntimeLinkFlags() []string {
	var inputs []string
	var search []string
	loader := ""
	for _, source := range m.NativeInputs {
		if source.Toolchain == nil {
			continue
		}
		for _, path := range source.Toolchain.RuntimeLinkInputs() {
			if !slices.Contains(inputs, path) {
				inputs = append(inputs, path)
			}
		}
		for _, dir := range source.Toolchain.RuntimeSearch {
			if !slices.Contains(search, dir) {
				search = append(search, dir)
			}
		}
		if source.Toolchain.RuntimeLoader != nil {
			loader = source.Toolchain.RuntimeLoader.Path
		}
	}
	if len(search) != 0 {
		// RUNPATH does not cover a shared library's transitive dependencies.
		inputs = append([]string{"-Xlinker", "--no-as-needed"}, inputs...)
	}
	if loader != "" {
		// Use the compiler-resolved glibc loader so Nix runtime libraries share one glibc.
		inputs = append(inputs, "-Xlinker", "--dynamic-linker", "-Xlinker", loader)
	}
	for _, dir := range search {
		if !slices.ContainsFunc(m.Links, func(value module.Link) bool { return value.Rpath == dir }) {
			inputs = append(inputs, "-Xlinker", "-rpath", "-Xlinker", dir)
		}
	}
	return inputs
}

func (m *Module) finishPlannedSystemSources(extra []string) error {
	cflags, _, err := m.nativeFlags()
	if err != nil {
		return err
	}
	cflags = withCompilerSysroot(m.compiler, m.target, append(cflags, extra...))
	cflags, err = link.ResolveFlagPaths(m.compiler, cflags)
	if err != nil {
		return err
	}
	return m.finishSystemSources(cflags, m.target, BuildOptions{})
}
