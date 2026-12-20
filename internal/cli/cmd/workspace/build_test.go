package workspace_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/cli/clitest"
)

func buildFixture(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	std, err := filepath.Abs("../../../../std")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("KIGUMI_PKG_CACHE", filepath.Join(t.TempDir(), "packages"))
	for path, text := range map[string]string{
		"workspace.kg":    "Workspace { format: \"1\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\nMember { path: \"app\" }\nMember { path: \"lib\" }\nMember { path: \"other\" }\n",
		"app/mod.kg":      string(clitest.Manifest("example.com/app", "Require { name: \"example.com/lib\", version: \"v0.0.0\" }\n")),
		"app/main.kg":     "import {value} from example.com/lib\nprint \"${value()}\"\n",
		"app/app_test.kg": "import test from std/test\nimport {value} from example.com/lib\ntest \"application\" { test.expectEq(value(), 42)? }\n",
		"app/mod.lock.kg": "unused member lock\n",
		"lib/mod.kg":      string(clitest.Manifest("example.com/lib", "")),
		"lib/lib.kg":      "pub fn value() -> Int { 42 }\n",
		"lib/lib_test.kg": "import test from std/test\ntest \"library\" { test.expectEq(value(), 42)? }\n",
		"other/mod.kg":    string(clitest.Manifest("example.com/other", "")),
		"other/lib.kg":    "pub fn unused() -> Int { 9 }\n",
	} {
		workspaceWrite(t, root, path, text)
	}
	workspaceOK(t, "workspace", "get", "-C", root, "--offline")
	return root, std
}

func workspaceWrite(t *testing.T, root, path, text string) {
	t.Helper()
	path = filepath.Join(root, path)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func workspaceOK(t *testing.T, args ...string) string {
	t.Helper()
	code, out, errOut := clitest.Execute(t, args...)
	if code != 0 {
		t.Fatalf("%v: exit %d\n%s%s", args, code, out, errOut)
	}
	return out
}

func TestWorkspaceCheckTestAndRun(t *testing.T) {
	root, std := buildFixture(t)
	file := filepath.Join(root, "workspace.kg")
	workspaceOK(t, "--std", std, "workspace", "check", "-C", root)
	out := workspaceOK(t, "--std", std, "workspace", "check", "-C", root, "--format", "json")
	if !json.Valid([]byte(out)) {
		t.Fatalf("workspace check must emit one JSON document: %s", out)
	}
	out = workspaceOK(t, "--std", std, "workspace", "test", "-C", root, "--list")
	if !strings.Contains(out, "application") || !strings.Contains(out, "library") {
		t.Fatal(out)
	}
	out = workspaceOK(t, "--std", std, "workspace", "test", "-C", root, "--member", "app", "--list")
	if !strings.Contains(out, "application") || strings.Contains(out, "library") {
		t.Fatalf("member test selection: %s", out)
	}
	workspaceOK(t, "--std", std, "workspace", "test", "-C", root)
	workspaceOK(t, "--std", std, "workspace", "test", "-C", root, "--filter", "application")
	if code, _, errOut := clitest.Execute(t, "--std", std, "workspace", "test", "-C", root, "--filter", "absent"); code == 0 || !strings.Contains(errOut, "no test matches") {
		t.Fatalf("unmatched filter: %d %s", code, errOut)
	}
	out = workspaceOK(t, "--std", std, "--workspace", file, "--no-local", "run", "--member", "app", ".")
	if out != "42\n" {
		t.Fatal(out)
	}
	workspaceWrite(t, root, "lib/lib.kg", "pub fn value() -> Int { 43 }\n")
	out = workspaceOK(t, "--std", std, "--workspace", file, "run", "--member", "app", "main.kg")
	if out != "43\n" {
		t.Fatalf("member edit: %s", out)
	}
	if got, _ := os.ReadFile(filepath.Join(root, "app/mod.lock.kg")); string(got) != "unused member lock\n" {
		t.Fatal("member lock changed")
	}
}

func TestWorkspaceBuildAndBuildProgram(t *testing.T) {
	root, std := buildFixture(t)
	file := filepath.Join(root, "workspace.kg")
	if out := workspaceOK(t, "--std", std, "workspace", "test", "-C", root, "--filter", "application", "--native"); strings.Contains(out, "SKIP") || !strings.Contains(out, "application") {
		t.Fatalf("native member test: %s", out)
	}
	binary := filepath.Join(t.TempDir(), "app")
	workspaceOK(t, "--std", std, "--workspace", file, "build", "--member", "app", "-o", binary, ".")
	if out, err := exec.Command(binary).CombinedOutput(); err != nil || string(out) != "42\n" {
		t.Fatalf("native: %s %v", out, err)
	}
	workspaceWrite(t, root, "app/build.kg", "import build from std/build\nimport {value} from example.com/lib\nfn configure(b: build.Builder) -> Void! {\n    if value() == 42 {\n        let app = b.executable(\"app\", \".\", b.request().target())?\n    }\n}\n")
	plan := workspaceOK(t, "--std", std, "--workspace", file, "build", "--member", "app", "--plan", ".")
	if !json.Valid([]byte(plan)) || !strings.Contains(plan, "app") {
		t.Fatalf("plan: %s", plan)
	}
	outDir := t.TempDir()
	workspaceOK(t, "--std", std, "--workspace", file, "build", "--member", "app", "--out-dir", outDir, ".")
	if out, err := exec.Command(filepath.Join(outDir, "app")).CombinedOutput(); err != nil || string(out) != "42\n" {
		t.Fatalf("build program native: %s %v", out, err)
	}
	workspaceOK(t, "--std", std, "workspace", "check", "-C", root, "--member", "app")
}

func TestWorkspaceBuildBoundaries(t *testing.T) {
	root, std := buildFixture(t)
	file := filepath.Join(root, "workspace.kg")
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--workspace", file, "run", "."}, "--member"},
		{[]string{"run", "--member", "app", filepath.Join(root, "app")}, "--workspace"},
		{[]string{"--workspace", file, "run", "--member", "example.com/app", "."}, "Member.path"},
		{[]string{"--workspace", file, "run", "--member", "app", "../lib/lib.kg"}, "inside member"},
		{[]string{"--workspace", file, "build", "--member", "app", "--release", "."}, "--release"},
		{[]string{"--workspace", file, "get", filepath.Join(root, "app")}, "does not support"},
		{[]string{"workspace", "check", "--release", "-C", root}, "--release"},
		{[]string{"run", filepath.Join(root, "app")}, "mod.lock.kg"},
	} {
		code, _, errOut := clitest.Execute(t, append([]string{"--std", std}, tc.args...)...)
		if code == 0 || !strings.Contains(errOut, tc.want) {
			t.Errorf("%v: %d %s; want %q", tc.args, code, errOut, tc.want)
		}
	}
	workspaceWrite(t, root, "app/main.kg", "import {unused} from example.com/other\nprint \"${unused()}\"\n")
	if code, _, errOut := clitest.Execute(t, "--std", std, "--workspace", file, "run", "--member", "app", "."); code == 0 || !strings.Contains(errOut, "example.com/other") {
		t.Fatalf("unrelated member import: %d %s", code, errOut)
	}
	if err := os.Remove(filepath.Join(root, "workspace.lock.kg")); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := clitest.Execute(t, "--std", std, "--workspace", file, "run", "--member", "app", "."); code == 0 || !strings.Contains(errOut, "workspace get") {
		t.Fatalf("missing shared lock: %d %s", code, errOut)
	}
}

func TestWorkspaceCheckReportsEveryMember(t *testing.T) {
	root, std := buildFixture(t)
	workspaceWrite(t, root, "app/main.kg", "missingInApplication()\n")
	workspaceWrite(t, root, "lib/lib.kg", "pub fn value() -> Int { missingInLibrary() }\n")
	code, out, errOut := clitest.Execute(t, "--std", std, "workspace", "check", "-C", root, "--format", "json")
	if code == 0 || !json.Valid([]byte(out)) || !strings.Contains(out, "missingInApplication") || !strings.Contains(out, "missingInLibrary") {
		t.Fatalf("multi-member diagnostics: %d %s %s", code, out, errOut)
	}
}
