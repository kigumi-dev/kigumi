package driver_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/toolchain/driver"
)

func TestSymlinkModuleRootLoadsSources(t *testing.T) {
	base := t.TempDir()
	real := filepath.Join(base, "real")
	if err := os.Mkdir(real, 0o755); err != nil {
		t.Fatal(err)
	}
	writeEntryScopeModule(t, real, map[string]string{
		"mod.kg":  "Module { name: \"app\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n",
		"main.kg": "print \"${missingValue}\"\n",
	})
	alias := filepath.Join(base, "alias")
	if err := os.Symlink(real, alias); err != nil {
		t.Fatal(err)
	}
	std, _ := filepath.Abs("../../../std")
	m, err := driver.LoadModule(alias, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std, Entry: "main.kg"})
	if err != nil {
		t.Fatal(err)
	}
	res, err := driver.Check(m)
	if err != nil {
		t.Fatal(err)
	}
	if !res.HasErrors() || !strings.Contains(res.Render(), "missingValue") {
		t.Fatalf("symlinked root did not load main.kg:\n%s", res.Render())
	}
}
