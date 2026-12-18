package driver

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"kigumi/internal/toolchain/module"
)

func nativePackagePath(prefix, scope string) string {
	if scope == "" {
		return ""
	}
	if scope == "." {
		if prefix == "" {
			return "main"
		}
		return prefix
	}
	if prefix == "" {
		return scope
	}
	return prefix + "/" + scope
}

func ValidateNativePackages(root string, mf module.ModFile) error {
	m := &Module{}
	for _, source := range mf.Sources {
		if err := m.validateNativePackage(root, source.Package); err != nil {
			return fmt.Errorf("Source: %w", err)
		}
	}
	for _, link := range mf.Links {
		if err := m.validateNativePackage(root, link.Package); err != nil {
			return fmt.Errorf("Link: %w", err)
		}
	}
	for _, options := range mf.Native {
		if err := m.validateNativePackage(root, options.Package); err != nil {
			return fmt.Errorf("Native: %w", err)
		}
	}
	return nil
}

func (m *Module) validateNativePackage(dir, scope string) error {
	if scope == "" {
		return nil
	}
	pkgDir := filepath.Join(dir, filepath.FromSlash(scope))
	if !withinSandbox([]string{dir}, pkgDir) {
		return fmt.Errorf("package %q resolves outside the module; choose a package directory inside it", scope)
	}
	for path := pkgDir; filepath.Clean(path) != filepath.Clean(dir); path = filepath.Dir(path) {
		if module.IsModuleRoot(path) {
			return fmt.Errorf("package %q belongs to a nested module; declare its native inputs in that module's mod.kg", scope)
		}
	}
	entries, err := os.ReadDir(pkgDir)
	if err != nil {
		return fmt.Errorf("package %q does not name a package directory; use an existing package relative to the module", scope)
	}
	for _, entry := range entries {
		if !entry.IsDir() && nativePackageFile(entry.Name()) {
			return nil
		}
	}
	for file := range m.overlay {
		if filepath.Dir(file) == resolvePath(m.compiler, pkgDir) && nativePackageFile(filepath.Base(file)) {
			return nil
		}
	}
	return fmt.Errorf("package %q has no Kigumi source files; use a package directory or omit package for module-wide inputs", scope)
}

func nativePackageFile(name string) bool {
	return strings.HasSuffix(name, ".kg") && !module.IsManifest(name) && name != BuildFileName
}

func (m *Module) nativeReachable() (map[string]bool, error) {
	if err := m.parseReachable(); err != nil {
		return nil, err
	}
	m.setOrder()
	roots := m.rootPackages()
	if !m.test && !m.allOwn && !m.allPackages {
		entry := m.Entry
		if entry == "" && m.artifactName != "" && len(m.rootDirs) == 1 {
			entry, _ = scriptUnder(m, m.rootDirs[0])
		}
		if entry == "" && m.rootDirs == nil && len(m.rootImports) == 0 {
			entry = m.defaultEntry()
		}
		if entry != "" {
			for _, name := range m.index.order {
				pkg := m.index.pkgs[name]
				if pkg.std || pkg.module != "" {
					continue
				}
				for _, file := range pkg.files {
					if file.display == entry {
						roots = append([]string{name}, m.rootImports...)
					}
				}
			}
		}
	}
	paths, err := m.reach(roots, false, false)
	if err != nil {
		return nil, err
	}
	reachable := make(map[string]bool, len(paths))
	for _, path := range paths {
		reachable[path] = true
	}
	return reachable, nil
}
