package workspace_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/cli/clitest"
)

func fmtFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	workspaceWrite(t, root, "workspace.kg", "Workspace { format: \"1\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\nMember { path: \"a\" }\nMember { path: \"b\" }\nMember { path: \"a/child\" }\n")
	for _, name := range []string{"a", "b", "a/child", "a/unlisted"} {
		workspaceWrite(t, root, name+"/mod.kg", string(clitest.Manifest("example.com/"+name, "Require { name: \"example.com/missing\", version: \"v1.0.0\" }\n")))
		workspaceWrite(t, root, name+"/main.kg", "let  x=1\n")
	}
	for _, name := range []string{"a/generated.derived.kg", "a/.cache/skip.kg", "a/node_modules/skip.kg", "a/vendor/skip.kg"} {
		workspaceWrite(t, root, name, "let  skip=2\n")
	}
	workspaceWrite(t, root, "loose.kg", "let  loose=3\n")
	workspaceWrite(t, root, "workspace.lock.kg", "unused invalid lock\n")
	return root
}

func fmtRead(t *testing.T, root, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestWorkspaceFmtSelectionWithoutResolution(t *testing.T) {
	root := fmtFixture(t)
	untouched := map[string]string{}
	for _, name := range []string{"a/child/main.kg", "a/unlisted/main.kg", "a/generated.derived.kg", "a/.cache/skip.kg", "a/node_modules/skip.kg", "a/vendor/skip.kg", "loose.kg", "workspace.kg", "workspace.lock.kg"} {
		untouched[name] = fmtRead(t, root, name)
	}
	args := []string{"--workspace", "../workspace.kg", "workspace", "fmt", "-C", filepath.Join(root, "b"), "--member", "a", "--member", "b", "--member", "a"}
	out := workspaceOK(t, args...)
	for _, name := range []string{"a/main.kg", "b/main.kg"} {
		heading := "==> " + filepath.Join(root, name) + " <==\nlet x = 1\n"
		if strings.Count(out, heading) != 1 || fmtRead(t, root, name) != "let  x=1\n" {
			t.Fatalf("print must select each member once without writing: %q", out)
		}
	}
	if strings.Contains(out, "child/main.kg") || strings.Contains(out, "unlisted/main.kg") || strings.Contains(out, "skip.kg") || strings.Contains(out, "generated.derived.kg") {
		t.Fatalf("formatted outside the selected modules: %s", out)
	}
	code, _, errOut := clitest.Execute(t, append(args, "--check")...)
	if code != 1 || !strings.Contains(errOut, "a/main.kg: not formatted") || !strings.Contains(errOut, "b/main.kg: not formatted") {
		t.Fatalf("check: %d %s", code, errOut)
	}
	workspaceOK(t, append(args, "-w")...)
	workspaceOK(t, append(args, "--check")...)
	for name, want := range untouched {
		if got := fmtRead(t, root, name); got != want {
			t.Errorf("%s changed: %q", name, got)
		}
	}
	for _, name := range []string{"a/mod.lock.kg", "b/mod.lock.kg"} {
		if _, err := os.Stat(filepath.Join(root, name)); !os.IsNotExist(err) {
			t.Fatalf("unexpected member lock %s: %v", name, err)
		}
	}
}

func TestWorkspaceFmtAllMembersAndMissingLock(t *testing.T) {
	root := fmtFixture(t)
	if err := os.Remove(filepath.Join(root, "workspace.lock.kg")); err != nil {
		t.Fatal(err)
	}
	workspaceOK(t, "workspace", "fmt", "-C", root, "-w")
	for _, name := range []string{"a/main.kg", "b/main.kg", "a/child/main.kg"} {
		if got := fmtRead(t, root, name); got != "let x = 1\n" {
			t.Fatalf("%s: %q", name, got)
		}
	}
	if got := fmtRead(t, root, "a/unlisted/main.kg"); got != "let  x=1\n" {
		t.Fatalf("unlisted module changed: %q", got)
	}
	if _, err := os.Stat(filepath.Join(root, "workspace.lock.kg")); !os.IsNotExist(err) {
		t.Fatalf("fmt created a lock: %v", err)
	}
}

func TestWorkspaceFmtContinuesAfterSourceErrors(t *testing.T) {
	root := fmtFixture(t)
	workspaceWrite(t, root, "a/main.kg", "fn (((\n")
	code, _, errOut := clitest.Execute(t, "workspace", "fmt", "-C", root, "-w", "--member", "a", "--member", "b")
	if code != 1 || !strings.Contains(errOut, "a/main.kg") {
		t.Fatalf("fmt: %d %s", code, errOut)
	}
	if got := fmtRead(t, root, "b/main.kg"); got != "let x = 1\n" {
		t.Fatalf("valid member after parse error was not formatted: %q", got)
	}
	if got := fmtRead(t, root, "a/main.kg"); got != "fn (((\n" {
		t.Fatalf("invalid source changed: %q", got)
	}
}
