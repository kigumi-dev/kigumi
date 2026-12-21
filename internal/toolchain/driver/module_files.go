package driver

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"kigumi/internal/base/platform"
	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/token"
	"kigumi/internal/toolchain/module"
)

func prefixedFile(prefix, name string) string {
	if prefix == "" || prefix == "." {
		return name
	}
	if name == "" {
		return prefix
	}
	return prefix + "/" + name
}

// indexScript records exactly the manifest-less script at entry as the module's
// sole own package file. A sibling .kg in the same directory is not part of the
// package, so nothing can resolve a name from it or report its diagnostics.
func (m *Module) indexScript(root, entry string) error {
	display := entry
	abs := filepath.Join(root, filepath.FromSlash(entry))
	if filepath.IsAbs(entry) {
		abs = entry
		rel, err := filepath.Rel(root, abs)
		if err != nil {
			return err
		}
		display = filepath.ToSlash(rel)
	}
	display = prefixedFile(m.opts.FilePrefix, display)
	src, overlaid := m.overlayAt(abs)
	var st os.FileInfo
	if !overlaid {
		var err error
		st, err = os.Stat(abs)
		if err != nil {
			return err
		}
	}
	dir := filepath.Dir(abs)
	relDir, err := filepath.Rel(root, dir)
	if err != nil {
		return err
	}
	pkgPath := filepath.ToSlash(relDir)
	if pkgPath == "." {
		pkgPath = ""
	}
	// A manifest-less script's directory forms package main, matching what the
	// directory walker names the root package of a module.
	if pkgPath == "" {
		pkgPath = "main"
	}
	if _, dup := m.index.pkgs[pkgPath]; dup {
		return fmt.Errorf("package %q is defined by two directories", pkgPath)
	}
	f := &indexedFile{name: filepath.Base(abs), display: display, diagPrefix: m.displayPrefix, abs: abs}
	if overlaid {
		f.src, f.loaded, f.overlay, f.size = src, true, true, int64(len(src))
	} else {
		f.size, f.mtime, f.ctime = st.Size(), st.ModTime().UnixNano(), changeTime(st)
	}
	m.index.pkgs[pkgPath] = &indexedPackage{path: pkgPath, dir: dir, files: []*indexedFile{f}}
	m.index.order = append(m.index.order, pkgPath)
	m.idxStats.PackagesIndexed++
	return nil
}

func (m *Module) overlayAt(path string) ([]byte, bool) {
	if len(m.overlay) == 0 {
		return nil, false
	}
	if src, ok := m.overlay[filepath.Clean(path)]; ok {
		return src, true
	}
	src, ok := m.overlay[resolvePath(m.compiler, path)]
	return src, ok
}

// indexPackage records the files of one directory as a package header, without reading them.
func (m *Module) indexPackage(dir, pkgPath, fileRel string, std, test bool) error {
	return m.indexPackageNamed(dir, pkgPath, fileRel, std, test, "")
}

func (m *Module) indexPackageNamed(dir, pkgPath, fileRel string, std, test bool, diagPrefix string) error {
	if err := m.validateWorkspaceFile(dir); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	names := map[string]bool{}
	// build.kg is the build program only at a module root, the root's own or
	// a dependency's; a package may still have a file of that name (std/build
	// does).
	atModuleRoot := module.SameDir(m.compiler, dir, m.Root) || module.IsModuleRoot(dir)
	isProgram := func(name string) bool { return name == BuildFileName && atModuleRoot }
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".kg") && !module.IsManifest(e.Name()) && !isProgram(e.Name()) {
			names[e.Name()] = true
		}
	}
	dirAbs := resolvePath(m.compiler, dir)
	for abs := range m.overlay {
		if filepath.Dir(abs) == dirAbs && strings.HasSuffix(abs, ".kg") && !module.IsManifest(filepath.Base(abs)) && !isProgram(filepath.Base(abs)) {
			names[filepath.Base(abs)] = true
		}
	}
	sorted := make([]string, 0, len(names))
	for name := range names {
		sorted = append(sorted, name)
	}
	sort.Strings(sorted)
	if m.fileOrder != nil {
		m.fileOrder(sorted)
	}
	smallStems := map[string]bool{}
	if m.sizeMin {
		for _, name := range sorted {
			if platform.Small(name) {
				smallStems[platform.Stem(name)] = true
			}
		}
	}
	var files []*indexedFile
	var skipped []string
	for _, name := range sorted {
		if strings.HasSuffix(name, "_test.kg") && !test {
			continue
		}
		if !platform.Small(name) && smallStems[platform.Stem(name)] {
			continue
		}
		full := filepath.Join(dir, name)
		if tagged, ok := m.platformFile(name); tagged && !ok {
			if !strings.HasSuffix(name, "_test.kg") {
				skipped = append(skipped, full)
			}
			continue
		}
		// Root-relative names keep golden output independent of the checkout path.
		display := name
		if fileRel != "" {
			display = fileRel + "/" + name
		}
		f := &indexedFile{name: name, display: display, diagPrefix: diagPrefix, abs: full}
		if src, ok := m.overlayAt(full); ok {
			f.src, f.loaded, f.overlay, f.size = src, true, true, int64(len(src))
		} else {
			st, err := os.Stat(full)
			if err != nil {
				return err
			}
			f.size, f.mtime, f.ctime = st.Size(), st.ModTime().UnixNano(), changeTime(st)
		}
		files = append(files, f)
	}
	if len(files) == 0 {
		m.noteOffTarget(pkgPath, skipped)
		return nil
	}
	// Files at the root of a manifest-less directory form package main:
	// the entry of a single-script module, which nothing needs to import.
	if pkgPath == "" {
		pkgPath = "main"
	}
	if _, dup := m.index.pkgs[pkgPath]; dup {
		return fmt.Errorf("package %q is defined by two directories", pkgPath)
	}
	m.index.pkgs[pkgPath] = &indexedPackage{path: pkgPath, dir: dir, std: std, files: files, skipped: skipped}
	m.index.order = append(m.index.order, pkgPath)
	m.idxStats.PackagesIndexed++
	return nil
}

// parsePackage parses an indexed package and publishes it in m.Packages.
func (m *Module) parsePackage(ip *indexedPackage) error {
	if ip.parsed {
		return nil
	}
	trees := make([]*syntax.Tree, 0, len(ip.files))
	testFiles := map[*syntax.Tree]bool{}
	for _, f := range ip.files {
		src, err := m.source(f)
		if err != nil {
			return err
		}
		file := token.NewFile(f.display, src)
		if f.diagPrefix != "" {
			file.DisplayName = displayFileName(f.diagPrefix, f.display)
		}
		m.fileStore().Add(file)
		tree := syntax.Parse(file)
		trees = append(trees, tree)
		if strings.HasSuffix(f.name, "_test.kg") {
			testFiles[tree] = true
		}
	}
	ip.parsed = true
	m.idxStats.PackagesParsed++
	m.idxStats.FilesParsed += len(trees)
	m.Packages[ip.path] = &Package{Path: ip.path, Dir: ip.dir, Files: trees, TestFiles: testFiles, Std: ip.std, Module: ip.module, ImportPrefixes: ip.importPrefixes, Unavailable: m.offTarget(ip.path, ip.skipped)}
	return nil
}

// loadPackage indexes and parses one directory at once, for packages nothing demands lazily (generated headers).
func (m *Module) loadPackage(dir, pkgPath, fileRel string, std, test bool) error {
	before := len(m.index.order)
	if err := m.indexPackage(dir, pkgPath, fileRel, std, test); err != nil {
		return err
	}
	if len(m.index.order) == before {
		return nil
	}
	return m.parsePackage(m.index.pkgs[m.index.order[before]])
}
