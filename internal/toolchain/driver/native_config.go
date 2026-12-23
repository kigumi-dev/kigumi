package driver

import (
	"fmt"
	"path/filepath"

	"kigumi/internal/toolchain/artifact"
	"kigumi/internal/toolchain/native/pkgconfig"
)

func (m *Module) recordedNativeConfig(root, path string, linking bool) (NativeInput, error) {
	input := NativeInput{Kind: "native"}
	resolved := filepath.Join(root, filepath.FromSlash(path))
	if !withinSandbox([]string{root}, resolved) {
		return input, fmt.Errorf("native config %q resolves outside the module", path)
	}
	input.Config = resolved
	record, err := pkgconfig.Read(resolved)
	if err != nil {
		return input, fmt.Errorf("native config %s: %w", path, err)
	}
	if err := record.Verify(); err != nil {
		return input, err
	}
	digest, err := artifact.DigestFile(resolved)
	if err != nil {
		return input, err
	}
	input.Inputs = append(input.Inputs, NativeContent{resolved, digest})
	for _, p := range record.Packages {
		input.Inputs = append(input.Inputs, NativeContent{p.Path, p.Digest})
	}
	compile, _ := pkgconfig.Flags(record.CFlags, false)
	input.CFlags = append(input.CFlags, record.CFlags...)
	roots := append(append([]string{}, compile.Include...), compile.FrameworkSearch...)
	if compile.Sysroot != "" {
		sysroot, err := nativeDirectoryPath("", compile.Sysroot)
		if err != nil {
			return input, err
		}
		input.Sysroot = sysroot
		roots = append(roots, sysroot)
	}
	for _, root := range roots {
		content, err := recordedNativeDirectory(root)
		if err != nil {
			return input, err
		}
		input.Inputs = append(input.Inputs, content...)
	}
	if !linking {
		if input.Sysroot != "" {
			input.CFlags = append(input.CFlags, sysrootIncludeFlags(m.target, input.Sysroot)...)
		}
		return input, nil
	}
	flags, _ := pkgconfig.Flags(record.LDFlags, true)
	if flags.Sysroot != "" {
		sysroot, err := nativeDirectoryPath("", flags.Sysroot)
		if err != nil {
			return input, err
		}
		if input.Sysroot != "" && input.Sysroot != sysroot {
			return input, fmt.Errorf("native config has conflicting compile and link sysroots")
		}
		input.Sysroot = sysroot
		content, err := recordedNativeDirectory(sysroot)
		if err != nil {
			return input, err
		}
		input.Inputs = append(input.Inputs, content...)
	}
	for _, root := range flags.Include {
		content, err := recordedNativeDirectory(root)
		if err != nil {
			return input, err
		}
		input.Inputs = append(input.Inputs, content...)
	}
	input.LDFlags = append(input.LDFlags, record.LDFlags...)
	for _, root := range append(append([]string{}, flags.Search...), flags.FrameworkSearch...) {
		if _, err := nativeDirectoryPath("", root); err != nil {
			return input, err
		}
	}
	if input.Sysroot != "" {
		input.CFlags = append(input.CFlags, sysrootIncludeFlags(m.target, input.Sysroot)...)
	}
	return input, nil
}

func nativeIncludeRoots(inputs []NativeContent) []string {
	var roots []string
	for _, input := range inputs {
		roots = append(roots, input.Path)
	}
	return roots
}
