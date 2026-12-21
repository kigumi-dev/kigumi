package workspace_test

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/cli/clitest"
	"kigumi/internal/lang/diag"
)

func TestWorkspaceBaselineDistinguishesMemberFiles(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", filepath.Join(t.TempDir(), "cache"))
	t.Setenv("KIGUMI_PKG_CACHE", filepath.Join(t.TempDir(), "packages"))
	t.Setenv("KIGUMI_LOCAL", "")
	workspaceWrite(t, root, "workspace.kg", "Workspace { format: \"1\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\nMember { path: \"a\" }\nMember { path: \"b\" }\n")
	workspaceWrite(t, root, "a/mod.kg", string(clitest.Manifest("example.com/a", "")))
	workspaceWrite(t, root, "a/main.kg", "let x: String = 1\nprint x\n")
	workspaceWrite(t, root, "b/mod.kg", string(clitest.Manifest("example.com/b", "")))
	workspaceWrite(t, root, "b/main.kg", "print \"ok\"\n")
	workspaceOK(t, "workspace", "get", "-C", root, "--offline")
	std, _ := filepath.Abs("../../../../std")
	baseline := filepath.Join(t.TempDir(), "baseline.json")
	code, out, errOut := clitest.Execute(t, "--std", std, "workspace", "check", "-C", root, "--format", "json", "--write-baseline", baseline)
	if code != 0 || !strings.Contains(out, "a/main.kg") {
		t.Fatalf("write baseline: exit %d stdout %q stderr %q", code, out, errOut)
	}
	var initial diag.MachineReport
	if err := json.Unmarshal([]byte(out), &initial); err != nil {
		t.Fatalf("initial json: %v\n%s", err, out)
	}
	if len(initial.Diagnostics) != 1 || initial.Diagnostics[0].File != "a/main.kg" {
		t.Fatalf("initial diagnostics = %+v", initial.Diagnostics)
	}
	workspaceWrite(t, root, "b/main.kg", "let x: String = 1\nprint x\n")
	code, out, errOut = clitest.Execute(t, "--std", std, "workspace", "check", "-C", root, "--format", "json", "--baseline", baseline)
	if code != 1 {
		t.Fatalf("check with baseline: exit %d stderr %q stdout %q", code, errOut, out)
	}
	var after diag.MachineReport
	if err := json.Unmarshal([]byte(out), &after); err != nil {
		t.Fatalf("after json: %v\n%s", err, out)
	}
	if len(after.Diagnostics) != 1 || after.Diagnostics[0].File != "b/main.kg" || after.Diagnostics[0].Code != "E400" {
		t.Fatalf("new member diagnostic was suppressed or misidentified: %+v", after.Diagnostics)
	}
}
