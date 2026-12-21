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

func TestWorkspaceBaselineIsPerMember(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("KIGUMI_PKG_CACHE", filepath.Join(t.TempDir(), "packages"))
	std, err := filepath.Abs("../../../../std")
	if err != nil {
		t.Fatal(err)
	}
	workspaceWrite(t, root, "workspace.kg", "Workspace { format: \"1\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\nMember { path: \"a\" }\nMember { path: \"b\" }\n")
	workspaceWrite(t, root, "a/mod.kg", string(clitest.Manifest("example.com/a", "")))
	workspaceWrite(t, root, "b/mod.kg", string(clitest.Manifest("example.com/b", "")))
	typeError := "let x: String = 1\nprint x\n"
	workspaceWrite(t, root, "a/main.kg", typeError)
	workspaceWrite(t, root, "b/main.kg", "print \"ok\"\n")
	if code, out, errOut := clitest.Execute(t, "workspace", "get", "-C", root, "--offline"); code != 0 {
		t.Fatalf("workspace get: exit %d out %q err %q", code, out, errOut)
	}

	baseline := filepath.Join(t.TempDir(), "baseline.json")
	if code, out, errOut := clitest.Execute(t, "--std", std, "workspace", "check", "-C", root, "--write-baseline", baseline); code != 0 {
		t.Fatalf("write baseline: exit %d out %q err %q", code, out, errOut)
	}
	type report struct {
		Diagnostics []struct {
			File, Message string
		} `json:"diagnostics"`
	}
	readReport := func(out string) report {
		t.Helper()
		var rep report
		if err := json.Unmarshal([]byte(out), &rep); err != nil {
			t.Fatalf("report is not JSON: %v\n%s", err, out)
		}
		return rep
	}
	code, out, errOut := clitest.Execute(t, "--std", std, "workspace", "check", "-C", root, "--baseline", baseline, "--format", "json")
	if code != 0 || errOut != "" {
		t.Fatalf("baselined clean: exit %d err %q", code, errOut)
	}
	if rep := readReport(out); len(rep.Diagnostics) != 0 {
		t.Fatalf("baselined clean diagnostics: %+v", rep.Diagnostics)
	}

	workspaceWrite(t, root, "b/main.kg", typeError)
	code, out, errOut = clitest.Execute(t, "--std", std, "workspace", "check", "-C", root, "--baseline", baseline, "--format", "json")
	if code != 1 || errOut != "" {
		t.Fatalf("new member error: exit %d err %q", code, errOut)
	}
	rep := readReport(out)
	if len(rep.Diagnostics) != 1 || rep.Diagnostics[0].File != "b/main.kg" {
		t.Fatalf("only b/main.kg should survive the baseline: %+v", rep.Diagnostics)
	}
	code, _, errOut = clitest.Execute(t, "--std", std, "workspace", "check", "-C", root, "--baseline", baseline)
	if code != 1 || !strings.Contains(errOut, " --> b/main.kg:") || strings.Contains(errOut, " --> a/main.kg:") {
		t.Fatalf("human workspace baseline: exit %d stderr %q", code, errOut)
	}

	// A baseline written by a single-module check uses unprefixed root-relative
	// names; workspace diagnostics now carry the member path and do not match it.
	legacy := filepath.Join(t.TempDir(), "legacy.json")
	if code, out, errOut := clitest.Execute(t, "--std", std, "check", "--write-baseline", legacy, filepath.Join(root, "a")); code != 0 {
		t.Fatalf("legacy baseline: exit %d out %q err %q", code, out, errOut)
	}
	code, out, errOut = clitest.Execute(t, "--std", std, "workspace", "check", "-C", root, "--baseline", legacy, "--format", "json")
	if code != 1 || errOut != "" {
		t.Fatalf("legacy baseline must not silence members: exit %d err %q", code, errOut)
	}
	rep = readReport(out)
	files := map[string]bool{}
	for _, d := range rep.Diagnostics {
		files[d.File] = true
	}
	if !files["a/main.kg"] || !files["b/main.kg"] {
		t.Fatalf("legacy baseline matched a workspace member: %+v", rep.Diagnostics)
	}
}
