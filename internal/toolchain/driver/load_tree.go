package driver

import (
	"io/fs"
	"path/filepath"
	"strings"

	"kigumi/internal/lang/token"
)

// indexTree records every directory under root as a package header; skip
// prunes subtrees that belong to another module.
func (m *Module) indexTree(root, prefix string, std, test bool, skip func(string) bool) error {
	walkRoot := root
	if real, err := filepath.EvalSymlinks(root); err == nil {
		walkRoot = real
	}
	return filepath.WalkDir(walkRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return nil
		}
		if path != walkRoot && (strings.HasPrefix(d.Name(), ".") || skip != nil && skip(path)) {
			return fs.SkipDir
		}
		rel, err := filepath.Rel(walkRoot, path)
		if err != nil {
			return err
		}
		pkgPath := filepath.ToSlash(rel)
		if pkgPath == "." {
			pkgPath = ""
		}
		fileRel := pkgPath
		if prefix != "" {
			pkgPath = strings.TrimSuffix(prefix+"/"+pkgPath, "/")
		}
		// The root module's file names stay root-relative so diagnostics
		// and editors find them on disk; dependencies keep the prefix.
		if root != m.Root {
			fileRel = pkgPath
		} else {
			fileRel = prefixedFile(m.opts.FilePrefix, fileRel)
		}
		diagPrefix := ""
		if root == m.Root && !std && m.displayPrefix != "" {
			diagPrefix = m.displayPrefix
		}
		return m.indexPackageNamed(path, pkgPath, fileRel, std, test, diagPrefix)
	})
}

func (m *Module) fileStore() *token.SourceStore {
	if m.FileStore == nil {
		m.FileStore = &token.SourceStore{}
	}
	return m.FileStore
}
