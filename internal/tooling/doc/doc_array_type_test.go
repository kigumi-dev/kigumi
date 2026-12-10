package doc_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/toolchain/driver"
	"kigumi/internal/tooling/doc"
)

// The prelude's array type has no identifier: its page and methods are headed `[T; N]`, and the
// `pub(module)` constructor only std uses stays out of the std docs.
func TestDocNamesTheArrayTypeInBrackets(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "app"), 0o755)
	os.WriteFile(filepath.Join(root, "app", "app.kg"), []byte("pub fn one() -> Int { 1 }\n"), 0o644)
	m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: "../../../std"})
	if err != nil {
		t.Fatal(err)
	}
	pages := doc.Module(m, doc.Options{Std: true})
	prelude := pages["std/prelude"]
	for _, want := range []string{"### [T; N]\n", "pub type [T; const N: usize]", "#### [T; N].len\n", "pub pure fn [T: Copy; N].get(self, index: usize) -> T?"} {
		if !strings.Contains(prelude, want) {
			t.Errorf("std/prelude page lacks %q", want)
		}
	}
	if strings.Contains(prelude, "adopt") {
		t.Error("std/prelude page documents the pub(module) adopt")
	}
	if array := pages["std/array"]; !strings.Contains(array, "pub pure fn generate[T, const N: usize](f: fn(usize) -> T) -> [T; N]") {
		t.Errorf("std/array page lacks generate:\n%s", array)
	}
}
