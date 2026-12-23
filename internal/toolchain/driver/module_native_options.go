package driver

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"

	"kigumi/internal/toolchain/artifact"
	"kigumi/internal/toolchain/module"
	"kigumi/internal/toolchain/native/link"
	"kigumi/internal/toolchain/policy"
)

func (m *Module) nativeWhen(when string) bool {
	if when == "" {
		return true
	}
	_, match := m.platformFile("native_" + when + ".c")
	return match
}

func (m *Module) nativeCompileOptions(dir string, options module.NativeOptions) (NativeInput, error) {
	input := NativeInput{Kind: "native", When: options.When}
	if options.Config != "" {
		var err error
		input, err = m.recordedNativeConfig(dir, options.Config, true)
		if err != nil {
			return input, err
		}
		input.When = options.When
	}
	for _, include := range options.Include {
		content, err := m.nativeDirectory(dir, include)
		if err != nil {
			return input, err
		}
		input.Inputs = append(input.Inputs, content)
		input.CFlags = append(input.CFlags, "-I"+content.Path)
	}
	for _, define := range options.Define {
		input.CFlags = append(input.CFlags, "-D"+define)
	}
	if options.Sysroot != "" {
		content, err := m.nativeDirectory(dir, options.Sysroot)
		if err != nil {
			return input, err
		}
		if input.Sysroot != "" {
			prior, err := nativeDirectoryPath(dir, input.Sysroot)
			if err != nil {
				return input, err
			}
			if prior != content.Path {
				return input, fmt.Errorf("Native config and declaration use conflicting sysroots")
			}
		}
		input.Inputs = append(input.Inputs, content)
		input.Sysroot = content.Path
		input.CFlags = append(input.CFlags, sysrootFlags(m.target, content.Path)...)
	}
	input.CFlags = append(input.CFlags, options.CFlags...)
	input.LDFlags = append(input.LDFlags, options.LDFlags...)
	return input, nil
}

func (m *Module) collectNativeOptions(native nativeModule, options module.NativeOptions) error {
	input, err := m.nativeCompileOptions(native.dir, options)
	if err != nil {
		return fmt.Errorf("%s: Native: %w", module.DisplayName(native.manifest), err)
	}
	input.Module, input.Package = native.manifest.Name, nativePackagePath(native.prefix, options.Package)
	m.appendNativeOptions(input)
	return nil
}

func (m *Module) appendNativeOptions(input NativeInput) {
	for _, prior := range m.NativeInputs {
		if reflect.DeepEqual(prior, input) {
			return
		}
	}
	m.NativeInputs = append(m.NativeInputs, input)
}

func (m *Module) nativeFlags() (cflags, ldflags []string, err error) {
	sysroot := ""
	for _, input := range m.NativeInputs {
		if input.Kind != "native" {
			continue
		}
		if input.Sysroot != "" {
			if sysroot != "" && input.Sysroot != sysroot {
				return nil, nil, fmt.Errorf("active Native declarations use conflicting sysroots %q and %q; select one SDK per artifact with package and when", sysroot, input.Sysroot)
			}
			sysroot = input.Sysroot
		}
		cflags = append(cflags, input.CFlags...)
		ldflags = append(ldflags, input.LDFlags...)
	}
	return cflags, ldflags, nil
}

func (m *Module) collectNativeLink(native nativeModule, value module.Link) error {
	if value.Framework != "" && m.target.OS != "darwin" && m.target.OS != "ios" {
		return fmt.Errorf("framework %q requires a Darwin or iOS target; declare Link with when: \"darwin\" or \"ios\"", value.Framework)
	}
	input := NativeInput{Kind: "link", Module: native.manifest.Name, Package: nativePackagePath(native.prefix, value.Package), When: value.When, Library: value.Library, Framework: value.Framework, Rpath: value.Rpath}
	for _, path := range []*string{&value.Search, &value.FrameworkSearch} {
		if *path == "" {
			continue
		}
		resolved, err := nativeDirectoryPath(native.dir, *path)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				return err
			}
			if !filepath.IsAbs(*path) {
				*path = filepath.Join(native.dir, filepath.FromSlash(*path))
			}
			m.Violations = append(m.Violations, policy.NativeLinkUnresolvedViolation(module.DisplayName(native.manifest), err.Error()))
			continue
		}
		*path = resolved
	}
	input.Search, input.FrameworkSearch = value.Search, value.FrameworkSearch
	m.appendNativeLink(value, input)
	return nil
}

func (m *Module) finishNative() error {
	if _, _, err := m.nativeFlags(); err != nil {
		return err
	}
	if err := m.finishRecordedLibraries(); err != nil {
		return err
	}
	for i := range m.NativeInputs {
		input := &m.NativeInputs[i]
		if systemSource(input.Kind) {
			if err := link.CheckSourceTarget(m.compiler, input.Kind, m.target); err != nil {
				return err
			}
			digest, err := artifact.DigestFile(input.Path)
			if err != nil {
				return err
			}
			input.Inputs = []NativeContent{{input.Path, digest}}
		}
		if input.Kind == "c" || input.Kind == "asm" {
			if digest, err := artifact.DigestFile(input.Path); err == nil {
				input.Inputs = []NativeContent{{input.Path, digest}}
			}
		}
		if input.Kind != "link" || (input.Library == "" && input.Framework == "") {
			continue
		}
		if m.target.Mobile() {
			continue
		}
		if id, ok := m.nativeLinkIdentity(input.Library, input.Framework, m.target); ok {
			input.Inputs = []NativeContent{{id.ResolvedPath, id.Digest}}
		}
	}
	return nil
}
