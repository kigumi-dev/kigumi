package workspace_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/cli/clitest"
)

func TestWorkspaceBuildRejectsUnknownMemberBeforeLockWrite(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", filepath.Join(t.TempDir(), "cache"))
	t.Setenv("KIGUMI_PKG_CACHE", filepath.Join(t.TempDir(), "packages"))
	t.Setenv("KIGUMI_LOCAL", "")
	workspaceWrite(t, root, "workspace.kg", "Workspace { format: \"1\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\nMember { path: \"app\" }\n")
	workspaceWrite(t, root, "app/mod.kg", string(clitest.Manifest("example.com/app", "")))
	workspaceWrite(t, root, "app/main.kg", "print \"ok\"\n")
	workspaceWrite(t, root, "app/build.kg", "import build from std/build\n\nfn configure(b: build.Builder) -> Void! {\n    let app = b.executable(\"app\", \".\", b.request().target())?\n}\n")
	file := filepath.Join(root, "workspace.kg")
	std, _ := filepath.Abs("../../../../std")
	code, _, errOut := clitest.Execute(t, "--std", std, "--workspace", file, "build", "--offline", "--plan", "--member", "appp", ".")
	if code == 0 || !strings.Contains(errOut, "Member.path") {
		t.Fatalf("unknown member: exit %d stderr %q", code, errOut)
	}
	if _, err := os.Stat(filepath.Join(root, "workspace.lock.kg")); !os.IsNotExist(err) {
		t.Fatalf("refused member selection created workspace.lock.kg: %v", err)
	}
	code, out, errOut := clitest.Execute(t, "--std", std, "--workspace", file, "build", "--offline", "--plan", "--member", "app", ".")
	if code != 0 || !strings.Contains(out, `"name": "app"`) {
		t.Fatalf("valid member build plan: exit %d stdout %q stderr %q", code, out, errOut)
	}
	if _, err := os.Stat(filepath.Join(root, "workspace.lock.kg")); err != nil {
		t.Fatalf("valid workspace build did not create lock: %v", err)
	}
}
