package session

import (
	"os"
	"path/filepath"
	"testing"
)

// A lone script with no ancestor mod.kg roots at its own directory, not the grandparent: an adjacent
// mod.local.kg must be visible and a sibling script one level up must stay out of the load.
func TestResolveRelativeTargetFindsParentModule(t *testing.T) {
	root := t.TempDir()
	app := filepath.Join(root, "app")
	for rel, body := range map[string]string{
		"mod.kg":          "Module { name: \"m\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n",
		"helper/value.kg": "pub fn v() -> Int { 1 }\n",
		"app/main.kg":     "print 1\n",
	} {
		full := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(app)
	for _, target := range []string{".", "main.kg"} {
		gotRoot, entry, scriptOnly, err := resolveTarget(target)
		if err != nil {
			t.Fatalf("resolveTarget(%q): %v", target, err)
		}
		if gotRoot != root || entry != "app/main.kg" || scriptOnly {
			t.Fatalf("resolveTarget(%q) = %s, %s, scriptOnly=%v; want parent module", target, gotRoot, entry, scriptOnly)
		}
	}
}

func TestModuleRootNoAncestorFallsBackToOwnDir(t *testing.T) {
	root := t.TempDir()
	scriptDir := filepath.Join(root, "lonescript")
	os.MkdirAll(scriptDir, 0o755)
	entry := filepath.Join(scriptDir, "main.kg")
	os.WriteFile(entry, []byte("print 1\n"), 0o644)

	if got := moduleRoot(entry); got != scriptDir {
		t.Errorf("moduleRoot(%s) = %s, want %s", entry, got, scriptDir)
	}
}

// A manifest-less cmd/app/main.kg script roots at cmd/app, not at the parent
// that has a cmd/ child directory.
func TestManifestlessCmdScriptRootsAtOwnDirectory(t *testing.T) {
	root := t.TempDir()
	app := filepath.Join(root, "cmd", "app")
	if err := os.MkdirAll(app, 0o755); err != nil {
		t.Fatal(err)
	}
	entry := filepath.Join(app, "main.kg")
	if err := os.WriteFile(entry, []byte("print 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{entry, app} {
		gotRoot, gotEntry, scriptOnly, err := resolveTarget(target)
		if err != nil {
			t.Fatalf("resolveTarget(%s): %v", target, err)
		}
		if gotRoot != app || gotEntry != "main.kg" || !scriptOnly {
			t.Fatalf("resolveTarget(%s) = %s, %s, scriptOnly=%v; want cmd/app script", target, gotRoot, gotEntry, scriptOnly)
		}
	}
	rootGot, entryGot, scriptOnly, err := resolveFileTarget(entry)
	if err != nil || rootGot != app || entryGot != "main.kg" || !scriptOnly {
		t.Fatalf("resolveFileTarget(%s) = %s, %s, scriptOnly=%v, %v; want own script root", entry, rootGot, entryGot, scriptOnly, err)
	}
}
