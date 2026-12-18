package driver

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"kigumi/internal/toolchain/module"
	"kigumi/internal/toolchain/policy"
)

type NativeInput struct {
	Kind    string `json:"kind"`
	Path    string `json:"path,omitempty"`
	Library string `json:"library,omitempty"`
	Search  string `json:"search,omitempty"`
	Module  string `json:"module,omitempty"`
	Package string `json:"package,omitempty"`
}

type nativeModule struct {
	dir, prefix string
	manifest    module.ModFile
}

func (m *Module) addNative(dir, prefix string, mf module.ModFile) error {
	for _, link := range mf.Links {
		if err := m.validateNativePackage(dir, link.Package); err != nil {
			return fmt.Errorf("%s: Link: %w", module.DisplayName(mf), err)
		}
		if link.Search != "" && !withinSandbox([]string{dir}, filepath.Join(dir, filepath.FromSlash(link.Search))) {
			return fmt.Errorf("%s: Link search path %q resolves outside the module", mf.Name, link.Search)
		}
	}
	for _, source := range mf.Sources {
		if err := m.validateNativePackage(dir, source.Package); err != nil {
			return fmt.Errorf("%s: Source: %w", module.DisplayName(mf), err)
		}
		if !withinSandbox([]string{dir}, filepath.Join(dir, filepath.FromSlash(source.Path))) {
			return fmt.Errorf("%s: Source %q resolves outside the module", mf.Name, source.Path)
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
			m.addExtraNative(m.opts)
		}
	}
	for _, used := range m.opts.nativeUses {
		m.mergeNative(used)
	}
	return nil
}

func (m *Module) collectNative(native nativeModule, reachable map[string]bool) error {
	dir, mf := native.dir, native.manifest
	active := func(scope string) bool { return scope == "" || reachable[nativePackagePath(native.prefix, scope)] }
	for _, link := range mf.Links {
		if !active(link.Package) {
			continue
		}
		origin := NativeInput{Kind: "link", Module: mf.Name, Package: nativePackagePath(native.prefix, link.Package)}
		if link.Search != "" {
			link.Search = filepath.Join(dir, filepath.FromSlash(link.Search))
			if _, err := os.Stat(link.Search); err != nil {
				m.Violations = append(m.Violations, policy.NativeLinkUnresolvedViolation(module.DisplayName(mf), link.Search))
			}
		}
		origin.Library, origin.Search = link.Library, link.Search
		m.appendNativeLink(link, origin)
	}
	for _, source := range mf.Sources {
		if !active(source.Package) {
			continue
		}
		files, skipped, err := m.selectSources(filepath.Join(dir, filepath.FromSlash(source.Path)), source.Asm)
		if err != nil {
			return fmt.Errorf("%s: Source %q: %w", mf.Name, source.Path, err)
		}
		if len(skipped) > 0 {
			m.SourceWarnings = append(m.SourceWarnings, policy.SourceFilesSkippedViolation(module.DisplayName(mf), source.Path, source.Asm, skipped))
		}
		for _, file := range files {
			if !withinSandbox([]string{dir}, file) {
				return fmt.Errorf("%s: Source %q resolves outside the module", mf.Name, source.Path)
			}
			kind := "c"
			if source.Asm {
				kind = "asm"
			}
			m.appendNativeSource(file, NativeInput{Kind: kind, Path: file, Module: mf.Name, Package: nativePackagePath(native.prefix, source.Package)})
		}
	}
	return nil
}

func (m *Module) appendNativeSource(file string, origin NativeInput) {
	for _, prior := range m.Sources {
		if filepath.Clean(prior) == filepath.Clean(file) {
			return
		}
	}
	m.Sources = append(m.Sources, file)
	m.NativeInputs = append(m.NativeInputs, origin)
}

func (m *Module) appendNativeLink(link module.Link, origin NativeInput) {
	for _, prior := range m.Links {
		if prior.Library == link.Library && prior.Search == link.Search {
			return
		}
	}
	m.Links = append(m.Links, link)
	m.NativeInputs = append(m.NativeInputs, origin)
}

func (m *Module) addExtraNative(opts LoadOptions) {
	for _, file := range opts.ExtraSources {
		m.appendNativeSource(file, NativeInput{Kind: "c", Path: file})
	}
	for _, link := range opts.ExtraLinks {
		m.appendNativeLink(link, NativeInput{Kind: "link", Library: link.Library, Search: link.Search})
	}
}

func (m *Module) mergeNative(other *Module) {
	for _, input := range other.NativeInputs {
		if input.Kind == "link" {
			m.appendNativeLink(module.Link{Library: input.Library, Search: input.Search}, input)
		} else {
			m.appendNativeSource(input.Path, input)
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
}

func appendNativeFinding(findings []policy.Violation, next policy.Violation) []policy.Violation {
	for _, prior := range findings {
		if prior.ID == next.ID && prior.Subject == next.Subject && slices.Equal(prior.Detail, next.Detail) {
			return findings
		}
	}
	return append(findings, next)
}
