package doc_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/toolchain/driver"
	"kigumi/internal/tooling/doc"
)

func TestDocKeepsFnTypeParameterNames(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "lib"), 0o755)
	src := "/// Callbacks.\npub type Ops = {\n    pub run fn(ctx: Int, count: Int) -> Int\n    pub plain pure fn(Int) -> Int\n}\n\n/// Applies a callback.\npub fn apply(cb: fn(value: Int) -> Int) -> Int {\n    cb(1)\n}\n"
	os.WriteFile(filepath.Join(root, "lib", "lib.kg"), []byte(src), 0o644)
	m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler()})
	if err != nil {
		t.Fatal(err)
	}
	page := doc.Module(m, doc.Options{})["lib"]
	for _, want := range []string{
		"pub run fn(ctx: Int, count: Int) -> Int",
		"pub plain pure fn(Int) -> Int",
		"pub fn apply(cb: fn(value: Int) -> Int) -> Int",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("missing %q in:\n%s", want, page)
		}
	}
}
