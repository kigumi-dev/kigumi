package build_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/cli/clitest"
	"kigumi/internal/cli/exit"
)

// TestBuildProgramCLI prints the plan of a build.kg-driven module and
// refuses the single-artifact flags with it.
func TestBuildProgramCLI(t *testing.T) {
	std, _ := filepath.Abs("../../../../std")
	example, _ := filepath.Abs("../../../../examples/build_system")
	code, out, errOut := clitest.Execute(t, "--std", std, "build", "--plan", example, "--", "--big")
	if code != 0 || !strings.Contains(out, "\"big\"") || !strings.Contains(out, "\"order\"") {
		t.Fatalf("plan: exit %d\n%s%s", code, out, errOut)
	}
	if code, _, _ := clitest.Execute(t, "--std", std, "build", "-o", "x", example); code != exit.Usage {
		t.Fatalf("-o with a build.kg should be a usage error, exit %d", code)
	}
	if _, err := os.Stat(filepath.Join(example, "app")); err == nil {
		t.Fatal("--plan must not build anything")
	}
}

func TestBuildPlanExitsNonZeroForAnArtifactWithoutAnEntry(t *testing.T) {
	std, _ := filepath.Abs("../../../../std")
	dir := t.TempDir()
	write := func(rel, body string) {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, rel)), 0o755)
		os.WriteFile(filepath.Join(dir, rel), []byte(body), 0o644)
	}
	write("mod.kg", "Module {\n    name: \"planentry\"\n}\nToolchain {\n    kigumi: Kigumi {\n        version: \">=0.1\"\n    }\n}\n")
	write("cmd/other/main.kg", "print \"x\"\n")
	write("build.kg", "import build from std/build\n\nfn configure(b: build.Builder) -> Void! {\n    let a = b.executable(\"a\", \"cmd/nope\", b.request().target())?\n}\n")
	code, out, errOut := clitest.Execute(t, "--std", std, "build", dir, "--plan")
	if code == 0 || !strings.Contains(errOut, `no entry file under "cmd/nope"`) || strings.Contains(out, `"name": "a"`) {
		t.Fatalf("plan: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

// TestBuildProgramInvalidBuildFileSyntax checks that an unparsable build.kg fails with E2199 before configure creates outputs.
func TestBuildProgramInvalidBuildFileSyntax(t *testing.T) {
	std, _ := filepath.Abs("../../../../std")
	root := t.TempDir()
	write := func(rel, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, rel), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("mod.kg", "Module {\n    name: \"badbuild\"\n}\nToolchain {\n    kigumi: Kigumi {\n        version: \">=0.1\"\n    }\n}\n")
	write("main.kg", "print \"x\"\n")
	write("build.kg", "import build from std/build\n\nfn configure(b: build.Builder) -> Void! {\n    let a = b.executable(\"app\", \"\", b.request().target())?\n")
	outDir := filepath.Join(t.TempDir(), "out")
	code, out, errOut := clitest.Execute(t, "--std", std, "build", "--plan", "--out-dir", outDir, root)
	if code != 1 || out != "" || !strings.Contains(errOut, "E2199") {
		t.Fatalf("invalid build.kg: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	if _, err := os.Stat(outDir); !os.IsNotExist(err) {
		t.Fatalf("output directory was created before build.kg parsed: %v", err)
	}
	code, _, errOut = clitest.Execute(t, "--std", std, "build", "-o", filepath.Join(t.TempDir(), "app"), root)
	if code != 1 || !strings.Contains(errOut, "E2199") {
		t.Fatalf("-o with invalid build.kg: exit %d, stderr %q", code, errOut)
	}
}

// TestBuildPlanRefusesAnUnsatisfiedZigPinOffline covers a module that pins a
// zig the store cannot satisfy under --offline: the plan must report the pin,
// never silently fall back to the plain C compiler.
func TestBuildPlanRefusesAnUnsatisfiedZigPinOffline(t *testing.T) {
	std, _ := filepath.Abs("../../../../std")
	root := t.TempDir()
	// Isolate the managed store and the tool search path so no real zig can satisfy the pin.
	t.Setenv("KIGUMI_ZIG_HOME", filepath.Join(root, "zig-home"))
	t.Setenv("KIGUMI_ZIG", "")
	t.Setenv("PATH", t.TempDir())
	write := func(rel, body string) {
		t.Helper()
		full := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("mod.kg", "Module { name: \"zigplan\" }\nToolchain {\n    kigumi: Kigumi { version: \">=0.1\" }\n    zig: Zig { version: \"0.17.0\" }\n}\n")
	write("cmd/app/main.kg", "print \"x\"\n")
	write("build.kg", "import build from std/build\n\nfn configure(b: build.Builder) -> Void! {\n    let a = b.executable(\"app\", \"cmd/app\", b.request().target())?\n}\n")
	code, out, errOut := clitest.Execute(t, "--std", std, "build", "--plan", "--offline", root)
	if code == 0 || !strings.Contains(errOut, "E1563") {
		t.Fatalf("an unsatisfiable zig pin under --offline must fail the plan, exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

// TestBuildProgramPlanHonorsNoLocal checks that the artifact facts reload the
// module with the same --no-local the first load honored: a mod.local.kg that
// points at a missing directory must not fail a plan that ignores it.
func TestBuildProgramPlanHonorsNoLocal(t *testing.T) {
	std, _ := filepath.Abs("../../../../std")
	root := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", filepath.Join(root, "xdg"))
	t.Setenv("KIGUMI_PKG_CACHE", filepath.Join(root, "pkg"))
	t.Setenv("KIGUMI_LOCAL", "")
	write := func(rel, body string) {
		t.Helper()
		full := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	dep := filepath.Join(root, "repos", "dep")
	write("repos/dep/mod.kg", string(clitest.Manifest("example.com/dep", "")))
	write("repos/dep/dep.kg", "pub fn v() -> Int {\n    1\n}\n")
	clitest.Git(t, dep, "init", "-q")
	clitest.Git(t, dep, "add", "-A")
	clitest.Git(t, dep, "commit", "-q", "-m", "one")
	clitest.Git(t, dep, "tag", "v1.0.0")
	write("app/mod.kg", string(clitest.Manifest("app", "Require {\n    name: \"example.com/dep\"\n    version: \"v1.0.0\"\n    url: \"file://"+dep+"\"\n}\n")))
	write("app/main.kg", "import dep from example.com/dep\nprint \"${dep.v()}\"\n")
	write("app/build.kg", "import build from std/build\n\nfn configure(b: build.Builder) -> Void! {\n    let a = b.executable(\"app\", \"\", b.request().target())?\n}\n")
	write("app/mod.local.kg", "Replace {\n    name: \"example.com/dep\"\n    path: \""+filepath.Join(root, "does-not-exist")+"\"\n}\n")
	app := filepath.Join(root, "app")
	if code, _, e := clitest.Execute(t, "--no-local", "get", app); code != 0 {
		t.Fatalf("get --no-local: %s", e)
	}
	if code, _, e := clitest.Execute(t, "--std", std, "--no-local", "check", app); code != 0 {
		t.Fatalf("check --no-local: %s", e)
	}
	code, out, errOut := clitest.Execute(t, "--std", std, "build", app, "--plan", "--no-local")
	if code != 0 || !strings.Contains(out, `"name": "app"`) {
		t.Fatalf("plan --no-local: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	if strings.Contains(errOut, "does-not-exist") {
		t.Fatalf("the ignored mod.local.kg must not be read: %s", errOut)
	}
}

func writeBuildProgramModule(t *testing.T, program string) string {
	t.Helper()
	root := t.TempDir()
	write := func(rel, body string) {
		t.Helper()
		full := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("mod.kg", string(clitest.Manifest("app", "")))
	write("cmd/app/main.kg", "print(\"hi\")\n")
	write("build.kg", program)
	return root
}

func TestBuildProgramConfigurePrintStaysOffPlanStdout(t *testing.T) {
	std, _ := filepath.Abs("../../../../std")
	root := writeBuildProgramModule(t, `import build from std/build

fn note(s: String) {
    print("out:${s}")
    eprint("err:${s}")
}

fn configure(b: build.Builder) -> Void! {
    note("configure")
    let a = b.executable("app", "cmd/app", b.request().target())?
}
`)
	code, out, errOut := clitest.Execute(t, "--std", std, "build", "--plan", root)
	if code != 0 {
		t.Fatalf("exit %d\nstdout %q\nstderr %q", code, out, errOut)
	}
	if !json.Valid([]byte(out)) || !strings.Contains(out, `"name": "app"`) {
		t.Fatalf("--plan stdout must be JSON only:\n%s\nstderr:\n%s", out, errOut)
	}
	if strings.Contains(out, "out:configure") || strings.Contains(out, "err:configure") {
		t.Fatalf("configure output leaked into plan stdout:\n%s", out)
	}
	if !strings.Contains(errOut, "out:configure\n") || !strings.Contains(errOut, "err:configure\n") {
		t.Fatalf("configure stdout/stderr missing from CLI stderr:\n%s", errOut)
	}
	if strings.Count(errOut, "out:configure\n") != 1 || strings.Count(errOut, "err:configure\n") != 1 {
		t.Fatalf("configure output should be emitted once per run:\n%s", errOut)
	}
}

func TestBuildProgramConfigurePanicKeepsOutput(t *testing.T) {
	std, _ := filepath.Abs("../../../../std")
	root := writeBuildProgramModule(t, `import build from std/build

fn configure(b: build.Builder) -> Void! {
    print("before-panic")
    eprint("before-panic-err")
    let o: Option[Int] = None
    let n = o.unwrap()
}
`)
	code, out, errOut := clitest.Execute(t, "--std", std, "build", "--plan", root)
	if code == 0 || out != "" {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	for _, want := range []string{"before-panic\n", "before-panic-err\n", "unwrap on None"} {
		if !strings.Contains(errOut, want) {
			t.Errorf("stderr lacks %q:\n%s", want, errOut)
		}
	}
}

func TestBuildProgramConfigureOutputLimitFails(t *testing.T) {
	std, _ := filepath.Abs("../../../../std")
	root := writeBuildProgramModule(t, `import build from std/build

fn configure(b: build.Builder) -> Void! {
    for true {
        print("0123456789")
    }
}
`)
	code, out, errOut := clitest.Execute(t, "--std", std, "build", "--plan", root)
	if code == 0 || out != "" || !strings.Contains(errOut, "64 KiB limit") {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}
