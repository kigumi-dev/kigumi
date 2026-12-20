package doc_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/token"
	"kigumi/internal/toolchain/driver"
	"kigumi/internal/tooling/doc"
)

const surfaceSrc = `import text from std/text

/// A counter.
pub static mut hits: i32 = 0

extern(C) {
    /// Absolute value.
    pub fn abs(x: i32) -> i32
    fn labs(x: i64) -> i64
}

export(C) {
    /// Exported double.
    pub fn twice(x: i32) -> i32 {
        x * 2
    }
}

/// Re-exported.
pub import text2 from std/text

/// A record.
pub type Rec = {
    /// The public name.
    pub name String
    secret Int
    pub mut count Int
}
`

func surfacePage(t *testing.T, opts doc.Options) string {
	t.Helper()
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "lib"), 0o755)
	os.WriteFile(filepath.Join(root, "lib", "lib.kg"), []byte(surfaceSrc), 0o644)
	m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler()})
	if err != nil {
		t.Fatal(err)
	}
	return doc.Module(m, opts)["lib"]
}

func TestDocCoversStaticAbiAndReexport(t *testing.T) {
	page := surfacePage(t, doc.Options{})
	for _, want := range []string{
		"## Statics", "pub static mut hits: i32 = 0", "A counter.",
		"extern(C) {\n    pub fn abs(x: i32) -> i32\n}", "Absolute value.",
		"export(C) {\n    pub fn twice(x: i32) -> i32\n}", "Exported double.",
		"## Re-exports", "pub import text2 from std/text",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("missing %q in:\n%s", want, page)
		}
	}
	for _, unwanted := range []string{"labs", "import text from", "secret"} {
		if strings.Contains(page, unwanted) {
			t.Errorf("private %q rendered:\n%s", unwanted, page)
		}
	}
}

func TestDocFieldDocAndPrivateFields(t *testing.T) {
	page := surfacePage(t, doc.Options{})
	want := "pub type Rec = {\n    /// The public name.\n    pub name String\n    pub mut count Int\n    // private fields omitted\n}"
	if !strings.Contains(page, want) {
		t.Errorf("missing public-only record in:\n%s", page)
	}
	all := surfacePage(t, doc.Options{All: true})
	for _, want := range []string{"    secret Int", "fn labs(x: i64) -> i64", "/// The public name."} {
		if !strings.Contains(all, want) {
			t.Errorf("--all missing %q in:\n%s", want, all)
		}
	}
	if strings.Contains(all, "import text from") {
		t.Errorf("--all rendered a private import:\n%s", all)
	}
}

func TestDocSkipsDependencyPackages(t *testing.T) {
	dep := syntax.Parse(token.NewFile("dep/dep.kg", []byte("pub fn dep() -> Int {\n    1\n}\n")))
	own := syntax.Parse(token.NewFile("own/own.kg", []byte("pub fn own() -> Int {\n    2\n}\n")))
	m := &driver.Module{
		Order: []string{"app/dep", "app/own"},
		Packages: map[string]*driver.Package{
			"app/dep": {Path: "app/dep", Module: "dep", Files: []*syntax.Tree{dep}},
			"app/own": {Path: "app/own", Files: []*syntax.Tree{own}},
		},
	}
	pages := doc.Module(m, doc.Options{})
	if _, ok := pages["app/dep"]; ok {
		t.Fatal("dependency package was rendered as module documentation")
	}
	if !strings.Contains(pages["app/own"], "### own") {
		t.Fatalf("own package missing: %v", pages)
	}
}

func TestDocShowsReexportedAliasesAndAllDeclarationKinds(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "dep"), 0o755)
	os.MkdirAll(filepath.Join(root, "lib"), 0o755)
	write := func(path, src string) {
		if err := os.WriteFile(filepath.Join(root, path), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("mod.kg", "Module {\n    name: \"app\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n")
	write("dep/dep.kg", `pub type Item = { pub n Int }
pub fn Item.size(self) -> Int { self.n }
pub interface Iface { fn get(self) -> Int }
pub const LIMIT = 3
pub static mut COUNT: i32 = 0
pub fn decode() -> Int { 1 }
`)
	write("lib/lib.kg", "pub import {Item as Entry, Iface, LIMIT, COUNT, decode as decodeUser} from app/dep\n")
	m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler()})
	if err != nil {
		t.Fatal(err)
	}
	page := doc.Module(m, doc.Options{})["app/lib"]
	for _, want := range []string{"### Entry", "#### Entry.size", "### decodeUser", "### Iface", "### LIMIT", "### COUNT"} {
		if !strings.Contains(page, want) {
			t.Errorf("missing %q in:\n%s", want, page)
		}
	}
}
