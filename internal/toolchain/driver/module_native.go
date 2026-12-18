package driver

import (
	"fmt"
	"path/filepath"
	"slices"

	"kigumi/internal/toolchain/module"
	"kigumi/internal/toolchain/native/link"
	"kigumi/internal/toolchain/policy"
)

type NativeInput struct {
	Kind            string                `json:"kind"`
	Config          string                `json:"config,omitempty"`
	Libraries       []NativeContent       `json:"libraries,omitempty"`
	Path            string                `json:"path,omitempty"`
	Library         string                `json:"library,omitempty"`
	Search          string                `json:"search,omitempty"`
	Module          string                `json:"module,omitempty"`
	Package         string                `json:"package,omitempty"`
	When            string                `json:"when,omitempty"`
	Framework       string                `json:"framework,omitempty"`
	FrameworkSearch string                `json:"frameworkSearch,omitempty"`
	Rpath           string                `json:"rpath,omitempty"`
	Sysroot         string                `json:"sysroot,omitempty"`
	CFlags          []string              `json:"cflags,omitempty"`
	LDFlags         []string              `json:"ldflags,omitempty"`
	Inputs          []NativeContent       `json:"inputs,omitempty"`
	Compiler        string                `json:"compiler,omitempty"`
	CXXStd          string                `json:"cxx_std,omitempty"`
	CXXRuntime      string                `json:"cxx_runtime,omitempty"`
	Toolchain       *link.SourceToolchain `json:"toolchain,omitempty"`
}

type nativeModule struct {
	dir, prefix string
	manifest    module.ModFile
}

func (m *Module) addNative(dir, prefix string, mf module.ModFile) error {
	for _, link := range mf.Links {
		if !m.nativeWhen(link.When) {
			continue
		}
		if err := m.validateNativePackage(dir, link.Package); err != nil {
			return fmt.Errorf("%s: Link: %w", module.DisplayName(mf), err)
		}
	}
	for _, source := range mf.Sources {
		if !m.nativeWhen(source.When) {
			continue
		}
		if err := m.validateNativePackage(dir, source.Package); err != nil {
			return fmt.Errorf("%s: Source: %w", module.DisplayName(mf), err)
		}
		if !withinSandbox([]string{dir}, filepath.Join(dir, filepath.FromSlash(source.Path))) {
			return fmt.Errorf("%s: Source %q resolves outside the module", mf.Name, source.Path)
		}
	}
	for _, options := range mf.Native {
		if m.nativeWhen(options.When) {
			if err := m.validateNativePackage(dir, options.Package); err != nil {
				return fmt.Errorf("%s: Native: %w", module.DisplayName(mf), err)
			}
		}
	}
	m.nativeModules = append(m.nativeModules, nativeModule{dir, prefix, mf})
	return nil
}

func (m *Module) selectNative() error {
	scoped := false
	for _, native := range m.nativeModules {
		for _, s := range native.manifest.Sources {
			scoped = scoped || s.Package != ""
		}
		for _, options := range native.manifest.Native {
			scoped = scoped || options.Package != ""
		}
		for _, l := range native.manifest.Links {
			scoped = scoped || l.Package != ""
		}
	}
	var reachable map[string]bool
	if scoped {
		var err error
		reachable, err = m.nativeReachable()
		if err != nil {
			return err
		}
	}
	for i, native := range m.nativeModules {
		if err := m.collectNative(native, reachable); err != nil {
			return err
		}
		if i == 0 {
			if err := m.addExtraNative(m.opts); err != nil {
				return err
			}
		}
	}
	for _, used := range m.opts.nativeUses {
		if err := m.mergeNative(used); err != nil {
			return err
		}
	}
	return m.finishNative()
}

func (m *Module) collectNative(native nativeModule, reachable map[string]bool) error {
	dir, mf := native.dir, native.manifest
	active := func(scope string) bool { return scope == "" || reachable[nativePackagePath(native.prefix, scope)] }
	for _, link := range mf.Links {
		if !active(link.Package) || !m.nativeWhen(link.When) {
			continue
		}
		if err := m.collectNativeLink(native, link); err != nil {
			return err
		}
	}
	for _, source := range mf.Sources {
		if !active(source.Package) || !m.nativeWhen(source.When) {
			continue
		}
		kind := source.Language()
		files, skipped, err := m.selectSources(filepath.Join(dir, filepath.FromSlash(source.Path)), kind)
		if err != nil {
			return fmt.Errorf("%s: Source %q: %w", mf.Name, source.Path, err)
		}
		if len(skipped) > 0 {
			m.SourceWarnings = append(m.SourceWarnings, policy.SourceFilesSkippedViolation(module.DisplayName(mf), source.Path, kind, skipped))
		}
		for _, file := range files {
			if !withinSandbox([]string{dir}, file) {
				return fmt.Errorf("%s: Source %q resolves outside the module", mf.Name, source.Path)
			}
			input := NativeInput{Kind: kind, Path: file, Module: mf.Name, Package: nativePackagePath(native.prefix, source.Package), When: source.When, Compiler: source.Compiler, CXXStd: source.CXXStd, CXXRuntime: source.CXXRuntime}
			if err := m.appendNativeSource(file, input); err != nil {
				return err
			}
		}
	}
	for _, options := range mf.Native {
		if active(options.Package) && m.nativeWhen(options.When) {
			if err := m.collectNativeOptions(native, options); err != nil {
				return err
			}
		}
	}
	return nil
}

func (m *Module) appendNativeSource(file string, origin NativeInput) error {
	for _, prior := range m.NativeInputs {
		if prior.Path == file && (systemSource(origin.Kind) || systemSource(prior.Kind)) && (prior.Kind != origin.Kind || prior.Compiler != origin.Compiler || prior.CXXStd != origin.CXXStd || prior.CXXRuntime != origin.CXXRuntime) {
			return fmt.Errorf("Source %q has conflicting language or compiler declarations; use one compiler and language per file", file)
		}
	}
	for _, prior := range m.Sources {
		if filepath.Clean(prior) == filepath.Clean(file) {
			return nil
		}
	}
	m.Sources = append(m.Sources, file)
	m.NativeInputs = append(m.NativeInputs, origin)
	return nil
}

func (m *Module) appendNativeLink(link module.Link, origin NativeInput) {
	for _, prior := range m.Links {
		if prior.Library == link.Library && prior.Search == link.Search && prior.Framework == link.Framework && prior.FrameworkSearch == link.FrameworkSearch && prior.Rpath == link.Rpath {
			return
		}
	}
	m.Links = append(m.Links, link)
	m.NativeInputs = append(m.NativeInputs, origin)
}

func (m *Module) addExtraNative(opts LoadOptions) error {
	for _, file := range opts.ExtraSources {
		if err := m.appendNativeSource(file, NativeInput{Kind: "c", Path: file}); err != nil {
			return err
		}
	}
	for _, link := range opts.ExtraLinks {
		m.appendNativeLink(link, NativeInput{Kind: "link", Library: link.Library, Search: link.Search})
	}
	return nil
}

func (m *Module) mergeNative(other *Module) error {
	for _, input := range other.NativeInputs {
		if input.Kind == "link" {
			m.appendNativeLink(module.Link{Library: input.Library, Search: input.Search, Framework: input.Framework, FrameworkSearch: input.FrameworkSearch, Rpath: input.Rpath}, input)
		} else if input.Kind == "native" || input.Kind == "header" {
			m.appendNativeOptions(input)
		} else {
			if err := m.appendNativeSource(input.Path, input); err != nil {
				return err
			}
		}
	}
	for _, v := range other.Violations {
		if v.ID == "release-native-link-unresolved" {
			m.Violations = appendNativeFinding(m.Violations, v)
		}
	}
	for _, v := range other.SourceWarnings {
		m.SourceWarnings = appendNativeFinding(m.SourceWarnings, v)
	}
	return nil
}

func appendNativeFinding(findings []policy.Violation, next policy.Violation) []policy.Violation {
	for _, prior := range findings {
		if prior.ID == next.ID && prior.Subject == next.Subject && slices.Equal(prior.Detail, next.Detail) {
			return findings
		}
	}
	return append(findings, next)
}
