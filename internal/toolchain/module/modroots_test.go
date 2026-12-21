package module_test

import (
	"os"
	"path/filepath"
	"testing"

	"kigumi/internal/toolchain/module"
)

func TestFindModuleRootFromRelativeSubdirectory(t *testing.T) {
	root := t.TempDir()
	work := filepath.Join(root, "module", "app")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "module", "mod.kg"), []byte("Module { name: \"m\" }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(work)
	got, ok := module.FindModuleRoot(".")
	if !ok || got != filepath.Join(root, "module") {
		t.Fatalf("FindModuleRoot(.) = %q, %v; want parent module", got, ok)
	}
	got, ok = module.FindManifestRoot(".")
	if !ok || got != filepath.Join(root, "module") {
		t.Fatalf("FindManifestRoot(.) = %q, %v; want parent module", got, ok)
	}
}
