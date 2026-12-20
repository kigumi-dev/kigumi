package doc_test

import (
	"os"
	"path/filepath"
	"testing"

	"kigumi/internal/toolchain/driver"
	"kigumi/internal/tooling/doc"
)

func TestModuleDocumentsRecordsDeclarationLines(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "lib"), 0o755); err != nil {
		t.Fatal(err)
	}
	src := `/// A shape.
pub type Shape = {
    pub side Int
}

/// Area of the shape.
pub fn Shape.area(self) -> Int {
    self.side
}
`
	if err := os.WriteFile(filepath.Join(root, "lib", "lib.kg"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler()})
	if err != nil {
		t.Fatal(err)
	}
	docs := doc.ModuleDocuments(m, doc.Options{})
	page, ok := docs["lib"]
	if !ok {
		t.Fatalf("module documents = %v, want lib", docs)
	}
	sources := page.Sources
	if len(sources) < 2 {
		t.Fatalf("sources = %#v, want Shape and Shape.area", sources)
	}
	want := map[string]doc.SourceRef{
		"Shape":      {Level: 3, Heading: "Shape", Path: "lib/lib.kg", Line: 2},
		"Shape.area": {Level: 4, Heading: "Shape.area", Path: "lib/lib.kg", Line: 7},
	}
	for _, ref := range sources {
		if ref.Level == 3 || ref.Level == 4 {
			if expected, ok := want[ref.Heading]; ok && ref != expected {
				t.Errorf("source %q = %#v, want %#v", ref.Heading, ref, expected)
			}
		}
	}
	for name, expected := range want {
		found := false
		for _, ref := range sources {
			if ref == expected {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("missing source for %s: %#v", name, sources)
		}
	}
}
