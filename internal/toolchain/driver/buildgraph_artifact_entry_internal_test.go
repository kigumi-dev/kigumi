package driver

import (
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/token"
)

func scriptModule(files ...string) *Module {
	m := &Module{Name: "app", Packages: map[string]*Package{}}
	for _, rel := range files {
		pkg := "app"
		if dir := filepath.ToSlash(filepath.Dir(rel)); dir != "." {
			pkg = "app/" + dir
		}
		p := m.Packages[pkg]
		if p == nil {
			p = &Package{Path: pkg}
			m.Packages[pkg] = p
			m.Order = append(m.Order, pkg)
		}
		p.Files = append(p.Files, syntax.Parse(token.NewFile(rel, []byte("print \"entry\"\n"))))
	}
	return m
}

func TestScriptUnderSelectsRootMainAndRejectsSiblingMains(t *testing.T) {
	t.Parallel()
	rootMain := scriptModule("main.kg", "a/main.kg")
	if got, err := scriptUnder(rootMain, ""); err != nil || got != "main.kg" {
		t.Fatalf("root main selection = %q, %v; want main.kg", got, err)
	}
	siblings := scriptModule("a/main.kg", "b/main.kg")
	if _, err := scriptUnder(siblings, ""); err == nil || !strings.Contains(err.Error(), "several entry files") {
		t.Fatalf("sibling mains: err = %v, want several entry files", err)
	}
	if got, err := scriptUnder(siblings, "b"); err != nil || got != "b/main.kg" {
		t.Fatalf("explicit dir selection = %q, %v; want b/main.kg", got, err)
	}
	entries := scriptModule("a/entry.kg", "b/entry.kg")
	if _, err := scriptUnder(entries, ""); err == nil || !strings.Contains(err.Error(), "several entry files") {
		t.Fatalf("sibling entries: err = %v, want several entry files", err)
	}
	pref := scriptModule("root.kg", "a/main.kg")
	if got, err := scriptUnder(pref, ""); err != nil || got != "a/main.kg" {
		t.Fatalf("nested main preference = %q, %v; want a/main.kg", got, err)
	}
	none := &Module{Name: "app", Packages: map[string]*Package{"app": {Path: "app"}}, Order: []string{"app"}}
	if _, err := scriptUnder(none, ""); err == nil || !strings.Contains(err.Error(), "no entry file") {
		t.Fatalf("empty scripts: err = %v, want no entry file", err)
	}
}
