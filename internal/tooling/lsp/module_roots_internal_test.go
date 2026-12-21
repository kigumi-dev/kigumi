package lsp

import (
	"os"
	"path/filepath"
	"testing"
)

// A directory with a cmd/ child is not a module root in the LSP either: files
// stay in the nearest mod.kg module, and manifest-less scripts root at their
// own directory.
func TestModuleRootIgnoresCmdChildDirectory(t *testing.T) {
	workspace := writeModule(t, map[string]string{
		"mod.kg":                               validManifestText(),
		"lib/lib.kg":                           "pub fn one() -> Int {\n    1\n}\n",
		"examples/counter/cmd/counter/main.kg": "import lib from app/lib\nprint(\"${lib.one()}\")\n",
	})
	s, _, _ := startServer(t, workspace, 0)
	for _, rel := range []string{"lib/lib.kg", "examples/counter/cmd/counter/main.kg"} {
		path := filepath.Join(workspace, filepath.FromSlash(rel))
		if got := s.moduleRoot(path); got != workspace {
			t.Errorf("moduleRoot(%s) = %s, want workspace root %s", rel, got, workspace)
		}
	}

	outside := t.TempDir()
	app := filepath.Join(outside, "cmd", "app")
	if err := os.MkdirAll(app, 0o755); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(app, "main.kg")
	if err := os.WriteFile(script, []byte("print(\"hi\")\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := s.moduleRoot(script); got != app {
		t.Errorf("moduleRoot(manifest-less cmd/app/main.kg) = %s, want its own directory %s", got, app)
	}
}
