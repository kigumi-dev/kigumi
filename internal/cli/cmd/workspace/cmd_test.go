package workspace_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/cli/clitest"
	workspaceconfig "kigumi/internal/toolchain/workspace"
)

func fixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "a"), 0o755); err != nil {
		t.Fatal(err)
	}
	for path, text := range map[string]string{
		"workspace.kg": "Workspace { format: \"1\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\nMember { path: \"a\" }\n",
		"a/mod.kg":     "Module { name: \"example.com/a\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n",
		"a/main.kg":    "print \"hello\"\n",
	} {
		if err := os.WriteFile(filepath.Join(root, path), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestWorkspaceList(t *testing.T) {
	root := fixture(t)
	for _, args := range [][]string{
		{"workspace", "list", "-C", root, "--json"},
		{"--workspace", filepath.Join(root, "workspace.kg"), "workspace", "list", "--json"},
		{"workspace", "list", "-C", filepath.Join(root, "a"), "--workspace", "../workspace.kg", "--json", "--no-local"},
	} {
		code, out, errOut := clitest.Execute(t, args...)
		if code != 0 || errOut != "" {
			t.Fatalf("%v: %d %s", args, code, errOut)
		}
		var ctx workspaceconfig.ResolutionContext
		if err := json.Unmarshal([]byte(out), &ctx); err != nil {
			t.Fatal(err)
		}
		if ctx.Mode != "workspace" || ctx.FormatVersion != 1 || len(ctx.Members) != 1 || ctx.Members[0].Name != "example.com/a" || ctx.LockPath != filepath.Join(root, "workspace.lock.kg") {
			t.Fatalf("context: %s", out)
		}
	}
	code, out, errOut := clitest.Execute(t, "workspace", "list", "-C", root)
	if code != 0 || errOut != "" || out != "a\texample.com/a\n" {
		t.Fatalf("list: %d %q %q", code, out, errOut)
	}
	if _, err := os.Stat(filepath.Join(root, "workspace.lock.kg")); !os.IsNotExist(err) {
		t.Fatalf("list wrote lock: %v", err)
	}
}

func TestWorkspaceSelectionFlags(t *testing.T) {
	root := fixture(t)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--workspace=", "workspace", "list", "-C", root}, "needs a file path"},
		{[]string{"--no-workspace", "workspace", "list", "-C", root}, "conflicts"},
		{[]string{"--workspace", filepath.Join(root, "workspace.kg"), "--no-workspace", "check", filepath.Join(root, "a")}, "conflicts"},
		{[]string{"--workspace", filepath.Join(root, "workspace.kg"), "build", "--release", filepath.Join(root, "a")}, "--release"},
		{[]string{"--workspace", filepath.Join(root, "workspace.kg"), "check", filepath.Join(root, "a")}, "workspace list"},
		{[]string{"workspace", "list", "-C", filepath.Join(root, "a")}, "workspace.kg"},
	} {
		code, _, errOut := clitest.Execute(t, tc.args...)
		if code == 0 || !strings.Contains(errOut, tc.want) {
			t.Errorf("%v: %d %q, want %q", tc.args, code, errOut, tc.want)
		}
	}
	std, _ := filepath.Abs("../../../../std")
	code, _, errOut := clitest.Execute(t, "--std", std, "--no-workspace", "check", filepath.Join(root, "a"))
	if code != 0 {
		t.Fatalf("independent member check: %s", errOut)
	}
}

func TestWorkspaceLocalFlag(t *testing.T) {
	root := fixture(t)
	local := filepath.Join(root, "a", "mod.local.kg")
	if err := os.WriteFile(local, []byte("Replace { name: \"example.com/a\", path: \".\" }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := clitest.Execute(t, "workspace", "list", "-C", root); code == 0 || !strings.Contains(errOut, "--no-local") {
		t.Fatalf("local conflict: %d %s", code, errOut)
	}
	if code, _, errOut := clitest.Execute(t, "workspace", "list", "-C", root, "--no-local"); code != 0 {
		t.Fatalf("no-local: %d %s", code, errOut)
	}
	t.Setenv("KIGUMI_LOCAL", "off")
	if code, _, errOut := clitest.Execute(t, "workspace", "list", "-C", root); code != 0 {
		t.Fatalf("KIGUMI_LOCAL=off: %d %s", code, errOut)
	}
}
