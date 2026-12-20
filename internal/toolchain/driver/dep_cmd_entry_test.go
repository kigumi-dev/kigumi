package driver_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/toolchain/driver"
)

// TestDependencyPackageUnderConsumerCmdIsNotAnEntry covers a dependency whose
// module path is nested under the consumer's own name, so its package path
// looks like the consumer's cmd/: it stays a library package, and a top-level
// statement there is still E915.
func TestDependencyPackageUnderConsumerCmdIsNotAnEntry(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write := func(dir, name, body string) {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("lib", "mod.kg", "Module {\n    name: \"example.com/app/cmd/lib\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n")
	write("lib", "lib.kg", "pub fn n() -> Int {\n    1\n}\nprint \"dep\"\n")
	write("app", "mod.kg", "Module {\n    name: \"example.com/app\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\nRequire { name: \"example.com/app/cmd/lib\", version: \"v1.0.0\" }\n")
	write("app", "mod.local.kg", "Replace { name: \"example.com/app/cmd/lib\", path: \"../lib\" }\n")
	write("app", "main.kg", "import {n} from example.com/app/cmd/lib\nprint \"${n()}\"\n")

	m, err := driver.LoadModule(filepath.Join(root, "app"), driver.LoadOptions{Compiler: testCompiler()})
	if err != nil {
		t.Fatal(err)
	}
	res, err := driver.Check(m)
	if err != nil {
		t.Fatal(err)
	}
	out := res.Render()
	if !strings.Contains(out, "E915") || !strings.Contains(out, "lib/lib.kg") {
		t.Fatalf("a dependency package under the consumer's cmd/ must be E915 if it has top-level statements, got:\n%s", out)
	}
}
