package workspace_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/lang/token"
	"kigumi/internal/toolchain/workspace"
)

func write(t *testing.T, root, name, text string) {
	t.Helper()
	p := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func member(t *testing.T, root, path, name string) {
	t.Helper()
	write(t, root, filepath.Join(path, "mod.kg"), fmt.Sprintf("Module { name: %q }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n", name))
}

func TestWorkspaceManifest(t *testing.T) {
	t.Parallel()
	good := `Workspace { format: "1" }
Toolchain { kigumi: Kigumi { version: ">=0.1" } }
Member { path: "." }
Member { path: "./lib//nested" }
`
	got, ds := workspace.Parse(token.NewFile("workspace.kg", []byte(good)))
	if len(ds) != 0 || got.Format != 1 || len(got.Members) != 2 || got.Members[1].Path != "lib/nested" || got.Toolchain.Kigumi.Version != ">=0.1" {
		t.Fatalf("%+v %+v", got, ds)
	}
	const toolchain = `; Toolchain { kigumi: Kigumi { version: ">=0.1" } }`
	for _, text := range []string{
		`Workspace { format: "2" }` + toolchain + `; Member { path: "a" }`,
		`Workspace { format: "1", name: "extra" }` + toolchain + `; Member { path: "a" }`,
		`Workspace { format: "1" }` + toolchain + `; Member { path: "a", alias: "b" }`,
		`Workspace { format: "1" }` + toolchain + `; Member { path: "a", version: "v1.0.0" }`,
		`Member { path: "a" }` + toolchain,
		`Workspace { format: "1" }; Member { path: "a" }`,
		`Workspace { format: "1" }` + toolchain,
		`Workspace { format: "1" }` + toolchain + `; Workspace { format: "1" }; Member { path: "a" }`,
		`Workspace { format: "1" }` + toolchain + `; Member { path: "a" }; Member { path: "./a" }`,
		`Workspace { format: "1" }; Member { path: "a" }` + toolchain + `; Toolchain { kigumi: Kigumi { version: ">=0.1" } }`,
		`let x = 1`,
	} {
		if _, ds := workspace.Parse(token.NewFile("workspace.kg", []byte(text))); len(ds) == 0 {
			t.Errorf("accepted %s", text)
		}
	}
	for _, path := range []string{"", "/abs", "../up", "a/../b", "a/*", "a/?", "a/[b]", `a\b`, "C:/a"} {
		if _, err := workspace.NormalizeMemberPath(path); err == nil {
			t.Errorf("accepted path %q", path)
		}
	}
}

func TestWorkspaceMembers(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	member(t, root, ".", "example.com/root")
	member(t, root, "parent", "example.com/parent")
	member(t, root, "parent/child", "example.com/child")
	member(t, root, "parent/unlisted", "example.com/unlisted")
	write(t, root, "parent/workspace.kg", `Workspace { format: "1" }; Toolchain { kigumi: Kigumi { version: ">=0.1" } }; Member { path: "unlisted" }`)
	write(t, root, "workspace.kg", `Workspace { format: "1" }; Toolchain { kigumi: Kigumi { version: ">=0.1" } }; Member { path: "." }; Member { path: "parent" }; Member { path: "parent/child" }`)
	c, err := workspace.Read(filepath.Join(root, "workspace.kg"), workspace.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if c.Mode != "workspace" || c.FormatVersion != 1 || len(c.Members) != 3 || c.Members[2].Name != "example.com/child" || c.LockPath != filepath.Join(root, "workspace.lock.kg") {
		t.Fatalf("context %+v", c)
	}
}

func TestWorkspaceMemberBoundaries(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, paths string
		setup       func(*testing.T, string)
		want        string
	}{
		{"missing", `Member { path: "absent" }`, func(t *testing.T, r string) {}, "absent"},
		{"no_manifest", `Member { path: "." }`, func(t *testing.T, r string) {}, "needs mod.kg"},
		{"same_name", `Member { path: "a" }; Member { path: "b" }`, func(t *testing.T, r string) { member(t, r, "a", "same"); member(t, r, "b", "same") }, "same module name"},
		{"same_directory", `Member { path: "a" }; Member { path: "b" }`, func(t *testing.T, r string) {
			member(t, r, "a", "a")
			if err := os.Symlink("a", filepath.Join(r, "b")); err != nil {
				t.Skip(err)
			}
		}, "same module name"},
		{"external_directory", `Member { path: "a" }`, func(t *testing.T, r string) {
			outside := t.TempDir()
			member(t, outside, ".", "a")
			if err := os.Symlink(outside, filepath.Join(r, "a")); err != nil {
				t.Skip(err)
			}
		}, "outside the workspace"},
		{"external_manifest", `Member { path: "a" }`, func(t *testing.T, r string) {
			outside := t.TempDir()
			member(t, outside, ".", "a")
			if err := os.MkdirAll(filepath.Join(r, "a"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(outside, "mod.kg"), filepath.Join(r, "a/mod.kg")); err != nil {
				t.Skip(err)
			}
		}, "mod.kg outside"},
		{"toolchain", `Member { path: "a" }`, func(t *testing.T, r string) {
			write(t, r, "a/mod.kg", "Module { name: \"a\" }\nToolchain { kigumi: Kigumi { version: \"999.0\" } }\n")
		}, "needs kigumi"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			tc.setup(t, root)
			write(t, root, "workspace.kg", `Workspace { format: "1" }; Toolchain { kigumi: Kigumi { version: ">=0.1" } }; `+tc.paths)
			_, err := workspace.Read(filepath.Join(root, "workspace.kg"), workspace.Options{})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %v, want %s", err, tc.want)
			}
		})
	}
}

func TestWorkspaceLocalBoundary(t *testing.T) {
	t.Parallel()
	parent := t.TempDir()
	root := filepath.Join(parent, "workspace")
	member(t, root, "a", "a")
	write(t, root, "workspace.kg", `Workspace { format: "1" }; Toolchain { kigumi: Kigumi { version: ">=0.1" } }; Member { path: "a" }`)
	write(t, parent, "mod.local.kg", `Replace { name: "outside", path: "missing" }`)
	file := filepath.Join(root, "workspace.kg")
	if _, err := workspace.Read(file, workspace.Options{}); err != nil {
		t.Fatalf("parent local leaked: %v", err)
	}
	write(t, root, "a/mod.local.kg", `Replace { name: "a", path: "." }`)
	if _, err := workspace.Read(file, workspace.Options{}); err == nil || !strings.Contains(err.Error(), "--no-local") {
		t.Fatalf("expected local conflict: %v", err)
	}
	if c, err := workspace.Read(file, workspace.Options{NoLocal: true}); err != nil || len(c.Members) != 1 {
		t.Fatalf("no-local disabled member: %+v %v", c, err)
	}
	write(t, root, "a/vendor/modules.txt", "vendor")
	if _, err := workspace.Read(file, workspace.Options{NoLocal: true}); err == nil || !strings.Contains(err.Error(), "vendor/modules.txt") {
		t.Fatalf("expected vendor conflict: %v", err)
	}
}
