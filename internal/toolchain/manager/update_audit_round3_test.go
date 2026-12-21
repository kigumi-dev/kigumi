package manager

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/toolchain/sri"
)

func TestUpdateUsesEnclosingManifestAndWorkspace(t *testing.T) {
	t.Setenv("KIGUMI_TOOLCHAIN_HOME", t.TempDir())
	t.Setenv("KIGUMI_TOOLCHAIN", "")
	for _, row := range []struct{ hex, tag string }{{"b", "v9.0.0"}, {"c", "v10.0.0"}} {
		commit, err := sri.CommitFromHex(strings.Repeat(row.hex, 40))
		if err != nil {
			t.Fatal(err)
		}
		writeStoredFakeToolchain(t, commit, row.tag)
	}
	root := t.TempDir()
	child := filepath.Join(root, "pkg")
	if err := os.Mkdir(child, 0o755); err != nil {
		t.Fatal(err)
	}
	mod := "Module { name: \"app\" }\nToolchain { kigumi: Kigumi { version: \">=9.0 <10.0\" } }\n"
	if err := os.WriteFile(filepath.Join(root, "mod.kg"), []byte(mod), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := testOptions()
	for _, cwd := range []string{root, child, root} {
		opts.Cwd = cwd
		choice, err := Update("", true, opts)
		if err != nil || choice.Tag != "v9.0.0" {
			t.Fatalf("update from %s: choice=%+v err=%v", cwd, choice, err)
		}
	}

	wsRoot := t.TempDir()
	if err := os.Mkdir(filepath.Join(wsRoot, "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	workspace := "Workspace { format: \"1\" }\nMember { path: \"app\" }\nToolchain { kigumi: Kigumi { version: \">=9.0 <10.0\" } }\n"
	if err := os.WriteFile(filepath.Join(wsRoot, "workspace.kg"), []byte(workspace), 0o644); err != nil {
		t.Fatal(err)
	}
	memberMod := "Module { name: \"member\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n"
	if err := os.WriteFile(filepath.Join(wsRoot, "app", "mod.kg"), []byte(memberMod), 0o644); err != nil {
		t.Fatal(err)
	}
	memberSub := filepath.Join(wsRoot, "app", "pkg")
	if err := os.MkdirAll(memberSub, 0o755); err != nil {
		t.Fatal(err)
	}
	opts.Cwd = wsRoot
	if choice, err := Update("", true, opts); err != nil || choice.Tag != "v9.0.0" {
		t.Fatalf("update at workspace root: choice=%+v err=%v", choice, err)
	}
	for _, cwd := range []string{filepath.Join(wsRoot, "app"), memberSub} {
		opts.Cwd = cwd
		if choice, err := Update("", true, opts); err != nil || choice.Tag != "v9.0.0" {
			t.Fatalf("update from workspace member %s: choice=%+v err=%v", cwd, choice, err)
		}
	}
	empty := t.TempDir()
	opts.Cwd = empty
	opts.WorkspaceFile = filepath.Join(wsRoot, "workspace.kg")
	if choice, err := Update("", true, opts); err != nil || choice.Tag != "v9.0.0" {
		t.Fatalf("update with explicit workspace: choice=%+v err=%v", choice, err)
	}
}
