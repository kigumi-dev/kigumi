package workspace_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/cli/clitest"
)

func TestWorkspaceFmtRejectsInvalidSelectionBeforeWriting(t *testing.T) {
	root := fmtFixture(t)
	for _, path := range []string{"missing", "example.com/a", "../a", "./a", filepath.Join(root, "a")} {
		t.Run(path, func(t *testing.T) {
			code, _, errOut := clitest.Execute(t, "workspace", "fmt", "-C", root, "-w", "--member", "a", "--member", path)
			if code == 0 || !strings.Contains(errOut, "Member.path") {
				t.Fatalf("selection: %d %s", code, errOut)
			}
			if got := fmtRead(t, root, "a/main.kg"); got != "let  x=1\n" {
				t.Fatalf("invalid selection changed a valid member: %q", got)
			}
		})
	}
}

func TestWorkspaceFmtFlags(t *testing.T) {
	root := fmtFixture(t)
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"check_write", []string{"workspace", "fmt", "-C", root, "--check", "-w"}, "--check and --write are incompatible"},
		{"workspace_disabled", []string{"workspace", "fmt", "-C", root, "--no-workspace", "-w"}, "conflicts with workspace selection"},
		{"positional", []string{"workspace", "fmt", "-C", root, "-w", "a"}, "unknown command"},
		{"ordinary_fmt", []string{"--workspace", filepath.Join(root, "workspace.kg"), "fmt", "-w", filepath.Join(root, "a")}, "does not support --workspace"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, _, errOut := clitest.Execute(t, tc.args...)
			if code == 0 || !strings.Contains(errOut, tc.want) {
				t.Fatalf("flags: %d %s", code, errOut)
			}
			if tc.name == "ordinary_fmt" && !strings.Contains(errOut, "kigumi workspace") {
				t.Fatalf("missing workspace guidance: %s", errOut)
			}
			if got := fmtRead(t, root, "a/main.kg"); got != "let  x=1\n" {
				t.Fatalf("invalid flags changed source: %q", got)
			}
		})
	}
}

func TestOrdinaryFmtStillTraversesNestedModules(t *testing.T) {
	root := fmtFixture(t)
	workspaceOK(t, "fmt", "-w", filepath.Join(root, "a"))
	if got := fmtRead(t, root, "a/child/main.kg"); got != "let x = 1\n" {
		t.Fatalf("ordinary fmt stopped at a module boundary: %q", got)
	}
}

func TestWorkspaceFmtRootMemberKeepsChildSeparate(t *testing.T) {
	root := t.TempDir()
	workspaceWrite(t, root, "workspace.kg", "Workspace { format: \"1\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\nMember { path: \".\" }\nMember { path: \"child\" }\n")
	workspaceWrite(t, root, "mod.kg", string(clitest.Manifest("example.com/root", "")))
	workspaceWrite(t, root, "workspace.lock.kg", "invalid shared lock {\n")
	manifest := fmtRead(t, root, "workspace.kg")
	workspaceWrite(t, root, "main.kg", "let  x=1\n")
	workspaceWrite(t, root, "child/mod.kg", string(clitest.Manifest("example.com/child", "")))
	workspaceWrite(t, root, "child/main.kg", "let  child=2\n")
	workspaceOK(t, "workspace", "fmt", "-C", root, "--member", ".", "-w")
	if got := fmtRead(t, root, "main.kg"); got != "let x = 1\n" {
		t.Fatalf("root member: %q", got)
	}
	if got := fmtRead(t, root, "child/main.kg"); got != "let  child=2\n" {
		t.Fatalf("unselected child: %q", got)
	}
	workspaceOK(t, "workspace", "fmt", "-C", root, "--member", ".", "--check")
	if got := fmtRead(t, root, "workspace.kg"); got != manifest {
		t.Fatalf("workspace manifest changed: %q", got)
	}
	if got := fmtRead(t, root, "workspace.lock.kg"); got != "invalid shared lock {\n" {
		t.Fatalf("workspace lock changed: %q", got)
	}
	t.Run("symlink_alias", func(t *testing.T) {
		alias := filepath.Join(t.TempDir(), "workspace")
		if err := os.Symlink(root, alias); err != nil {
			t.Skipf("symlinks unsupported: %v", err)
		}
		workspaceOK(t, "workspace", "fmt", "-C", alias, "--member", ".", "--check")
		workspaceOK(t, "workspace", "fmt", "-C", root, "--workspace", filepath.Join(alias, "workspace.kg"), "--member", ".", "-w")
		if got := fmtRead(t, root, "workspace.kg"); got != manifest {
			t.Fatalf("aliased workspace manifest changed: %q", got)
		}
		if got := fmtRead(t, root, "workspace.lock.kg"); got != "invalid shared lock {\n" {
			t.Fatalf("aliased workspace lock changed: %q", got)
		}
	})
}
