package module_test

import (
	"os"
	"path/filepath"
	"testing"

	"kigumi/internal/toolchain/module"
)

func TestIsModuleRootRequiresManifest(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "cmd", "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	if module.IsModuleRoot(root) {
		t.Fatalf("IsModuleRoot(%s) = true without mod.kg; a cmd/ child must not make a module root", root)
	}
	if err := os.WriteFile(filepath.Join(root, "mod.kg"), []byte("Module { name: \"m\" }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !module.IsModuleRoot(root) {
		t.Fatalf("IsModuleRoot(%s) = false with mod.kg", root)
	}
	got, ok := module.FindModuleRoot(filepath.Join(root, "cmd", "app"))
	if !ok || got != root {
		t.Fatalf("FindModuleRoot(cmd/app) = %q, %v; want %q", got, ok, root)
	}
}

func TestFindModuleRootDoesNotUseCmdAncestor(t *testing.T) {
	root := t.TempDir()
	app := filepath.Join(root, "cmd", "app")
	if err := os.MkdirAll(app, 0o755); err != nil {
		t.Fatal(err)
	}
	if got, ok := module.FindModuleRoot(app); ok {
		t.Fatalf("FindModuleRoot(%s) = %q, true; want no root from a cmd/ ancestor", app, got)
	}
	if got, ok := module.FindManifestRoot(app); ok {
		t.Fatalf("FindManifestRoot(%s) = %q, true; want no manifest root", app, got)
	}
}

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
