package driver

import (
	"fmt"
	"path/filepath"
	"sort"

	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/diag"
	"kigumi/internal/toolchain/module"
)

type scriptCandidate struct {
	pkg  string
	tree *syntax.Tree
}

// scriptManifest reads a script's leading manifest records and removes them from the tree so the checker never sees them; inside a module they belong in mod.kg.
func (m *Module) scriptManifest(hasMod bool) error {
	var files []scriptCandidate
	for _, p := range m.Packages {
		for _, t := range p.Files {
			files = append(files, scriptCandidate{pkg: p.Path, tree: t})
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].tree.File.Name < files[j].tree.File.Name })
	for _, f := range files {
		t := f.tree
		mf, n, ds := module.ScriptManifest(t)
		if n == 0 {
			continue
		}
		if hasMod {
			return fmt.Errorf("%s: manifest records go in %s, not in a file of a module", t.File.Name, module.ManifestName)
		}
		if m.Entry != "" {
			if filepath.ToSlash(t.File.Name) != filepath.ToSlash(m.Entry) {
				return fmt.Errorf("%s carries manifest records; only the entry %s may", t.File.Name, m.Entry)
			}
		} else if f.pkg != "main" && f.pkg != "" {
			return fmt.Errorf("%s carries manifest records; only the entry may", t.File.Name)
		}
		if m.ScriptFile != "" {
			return fmt.Errorf("%s and %s both carry manifest records; only the entry may", m.ScriptFile, t.File.Name)
		}
		if mf.KigumiVersion() == "" && len(ds) == 0 {
			ds = append(ds, diag.Errorf(diag.Location{Span: t.List(t.Root).At(0).Span()}, "a script with manifest records needs `Toolchain { kigumi: Kigumi { version: \">=0.1\" } }` first").WithHelp(`add Toolchain { kigumi: Kigumi { version: ">=0.1" } } before the script statements`))
		}
		if d, ok := diag.FirstError(ds); ok {
			return fmt.Errorf("%s", diag.RenderAll(t.File, []diag.Diagnostic{d}))
		}
		t.DropRootItems(n)
		m.Manifest, m.ScriptFile = mf, t.File.Name
	}
	return nil
}
