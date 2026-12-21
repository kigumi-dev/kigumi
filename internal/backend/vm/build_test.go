package vm_test

import (
	"bytes"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/backend/vm"
	mirbuild "kigumi/internal/compiler/mir/build"
	mirplan "kigumi/internal/compiler/mir/plan"
	"kigumi/internal/compiler/sem"
	"kigumi/internal/compiler/syntax"
	"kigumi/internal/devkit/semfixture"
	"kigumi/internal/lang/token"
	"kigumi/internal/toolchain/buildgraph"
	"kigumi/internal/toolchain/contract/schema"
)

func evalBuild(t *testing.T, src string, flags []string) (*buildgraph.Graph, error) {
	return evalBuildTo(t, src, flags, io.Discard, io.Discard)
}

func evalBuildTo(t *testing.T, src string, flags []string, stdout, stderr io.Writer) (*buildgraph.Graph, error) {
	t.Helper()
	build := &sem.Package{Path: "build", Files: []*syntax.Tree{syntax.Parse(token.NewFile("build.kg", []byte(src)))}}
	res := sem.CheckWith(&sem.Module{Packages: append(semfixture.LoadStd(t, "../../../std"), build), BuildProgram: "build"}, schema.GenerateDerive)
	if res.HasErrors() {
		t.Fatalf("check errors:\n%s", res.Render())
	}
	fn := res.PackageMember(res.PackageByPath("build"), "configure")
	root, out := t.TempDir(), t.TempDir()
	prog := mirbuild.Program(res)
	if err := mirplan.Apply(prog, mirplan.Transform{Name: "plan-rc", Run: mirplan.RC}); err != nil {
		t.Fatalf("plan-rc: %v", err)
	}
	return vm.EvalBuild(prog, fn, buildgraph.Request{Flags: flags}, buildgraph.Roots{Roots: []string{root, out}, Host: buildgraph.Target{Sys: "posix"}}, stdout, stderr)
}

// TestEvalBuild records artifacts, files, a tool step and links from a
// configure body without touching the file system.
func TestEvalBuild(t *testing.T) {
	t.Parallel()
	src := `import build from std/build

fn configure(b: build.Builder) -> Void! {
    let sdk = b.framework("acme/sdk", "1.0")
    let key = b.secret("KEY")
    let cfg = b.write("cfg.txt", "hello")?
    let lib = b.library("core", "core", b.target("x86_64-freestanding"))?
    let gen = b.runToolOutput(sdk, "gen", Array.of("--in", "$in:0", "--out", "$out:0", "--key", "$secret:0"), Array.of(cfg, lib.output()), "gen.c", Array.of(key))?
    let app = b.executable("app", "cmd/app", b.request().target())?
    app.addSource(gen)
    app.addLink("m", "")
    app.uses(lib)
    if b.request().flag("sim") {
        app.addLink("sim", "")
    }
}
`
	g, err := evalBuild(t, src, []string{"sim"})
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Artifacts) != 2 || g.Artifacts[0].Kind != "library" || g.Artifacts[0].Target.Triple != "x86_64-freestanding" || g.Artifacts[1].Name != "app" || g.Artifacts[1].Dir != "cmd/app" {
		t.Fatalf("artifacts: %+v %+v", g.Artifacts[0], g.Artifacts[1])
	}
	app := g.Artifacts[1]
	if len(app.Uses) != 1 || app.Uses[0] != 0 || len(app.ExtraLinks) != 2 || app.ExtraLinks[1].Library != "sim" || len(app.ExtraSources) != 1 {
		t.Fatalf("app edges: %+v", app)
	}
	if len(g.Frameworks) != 1 || len(g.Secrets) != 1 || g.Secrets[0].Name != "KEY" || len(g.ToolSteps) != 1 {
		t.Fatalf("refs: %+v %+v %+v", g.Frameworks, g.Secrets, g.ToolSteps)
	}
	step := g.ToolSteps[0]
	if step.Tool != "gen" || len(step.Inputs) != 2 || len(step.Outputs) != 1 || g.Files[step.Outputs[0]].Path != "gen.c" || g.Files[step.Inputs[1]].Kind != "artifactOutput" || g.Files[step.Inputs[0]].Kind != "generated" {
		t.Fatalf("step: %+v files %+v", step, g.Files)
	}
	if app.Provenance.Package != "build" || step.Provenance.Package != "build" {
		t.Fatalf("provenance: %+v", app.Provenance)
	}
}

// TestEvalBuildRefusals: configure fails on a path outside the sandbox and
// on host effects.
func TestEvalBuildRefusals(t *testing.T) {
	t.Parallel()
	_, err := evalBuild(t, "import build from std/build\n\nfn configure(b: build.Builder) -> Void! {\n    let f = b.file(\"../escape.c\")?\n    let app = b.executable(\"app\", \"cmd\", b.request().target())?\n    app.addSource(f)\n}\n", nil)
	if err == nil || !strings.Contains(err.Error(), "outside") {
		t.Fatalf("expected a sandbox refusal, got %v", err)
	}
	_, err = evalBuild(t, "import build from std/build\nimport time from std/time\n\nfn configure(b: build.Builder) -> Void! {\n    let n = time.now()\n    let app = b.executable(\"app\", \"cmd\", b.request().target())?\n}\n", nil)
	if err == nil || !strings.Contains(err.Error(), "not available at compile time") {
		t.Fatalf("expected the host-effect refusal, got %v", err)
	}
	_, err = evalBuild(t, "import build from std/build\n\nfn configure(b: build.Builder) -> Void! {\n    let a = b.executable(\"app\", \"cmd\", b.request().target())?\n    let d = b.executable(\"app\", \"other\", b.request().target())?\n}\n", nil)
	if err == nil || !strings.Contains(err.Error(), "declared twice") {
		t.Fatalf("expected the duplicate-artifact error, got %v", err)
	}
	_ = bytes.MinRead
	_ = filepath.Join
}

func TestEvalBuildArtifactDirRefusesParentSegments(t *testing.T) {
	t.Parallel()
	for _, dir := range []string{"..", "../x", "cmd/../..", "cmd/../../x", "a/.."} {
		_, err := evalBuild(t, "import build from std/build\n\nfn configure(b: build.Builder) -> Void! {\n    let a = b.executable(\"app\", \""+dir+"\", b.request().target())?\n}\n", nil)
		if err == nil || !strings.Contains(err.Error(), "root-relative") {
			t.Errorf("executable dir %q: expected a root-relative refusal, got %v", dir, err)
		}
	}
}

// TestEvalBuildOutputNameRefusals covers BUILD-001/BUILD-002: an output
// name of "." or ".." would resolve to the output directory itself or
// its parent once joined, so declaration must reject it up front.
func TestEvalBuildOutputNameRefusals(t *testing.T) {
	t.Parallel()
	for _, name := range []string{".", ".."} {
		_, err := evalBuild(t, "import build from std/build\n\nfn configure(b: build.Builder) -> Void! {\n    let f = b.write(\""+name+"\", \"x\")?\n}\n", nil)
		if err == nil || !strings.Contains(err.Error(), "bare file name") {
			t.Errorf("write(%q): expected a bare-name refusal, got %v", name, err)
		}
		_, err = evalBuild(t, "import build from std/build\n\nfn configure(b: build.Builder) -> Void! {\n    let a = b.executable(\""+name+"\", \"cmd\", b.request().target())?\n}\n", nil)
		if err == nil || !strings.Contains(err.Error(), "bare name") {
			t.Errorf("executable(%q): expected a bare-name refusal, got %v", name, err)
		}
		_, err = evalBuild(t, "import build from std/build\n\nfn configure(b: build.Builder) -> Void! {\n    let fw = b.framework(\"acme/sdk\", \"1.0\")\n    let o = b.runToolOutput(fw, \"gen\", Array.of(\"$out:0\"), Array.empty[build.FilePath](), \""+name+"\", Array.empty[build.Secret]())?\n}\n", nil)
		if err == nil || !strings.Contains(err.Error(), "bare file name") {
			t.Errorf("runToolOutput(%q): expected a bare-name refusal, got %v", name, err)
		}
	}
}

func TestEvalBuildPanicNamesTheLineInBuildKg(t *testing.T) {
	t.Parallel()
	src := `import build from std/build

fn configure(b: build.Builder) -> Void! {
    let o: Option[Int] = None
    let n = o.unwrap()
    let w = b.write("a.txt", "x")?
}
`
	_, err := evalBuild(t, src, nil)
	if err == nil || !strings.Contains(err.Error(), "unwrap on None at build.kg:5") {
		t.Fatalf("err = %v, want the panic at build.kg:5", err)
	}
}

func TestEvalBuildPrintCapture(t *testing.T) {
	t.Parallel()
	src := `import build from std/build

fn note(s: String) {
    print(s)
    eprint("err:${s}")
}

fn configure(b: build.Builder) -> Void! {
    note("configure")
}
`
	var out, errOut bytes.Buffer
	g, err := evalBuildTo(t, src, nil, &out, &errOut)
	if err != nil {
		t.Fatal(err)
	}
	if g == nil || out.String() != "configure\n" || errOut.String() != "err:configure\n" {
		t.Fatalf("graph=%v stdout=%q stderr=%q", g, out.String(), errOut.String())
	}
}

func TestEvalBuildOutputBudgetBoundary(t *testing.T) {
	t.Parallel()
	body := func(payload string, extra string) string {
		return "import build from std/build\n\nfn configure(b: build.Builder) -> Void! {\n    print(\"" + payload + "\")\n" + extra + "}\n"
	}
	exact := strings.Repeat("a", vm.BuildOutputLimit-1)
	var out bytes.Buffer
	if _, err := evalBuildTo(t, body(exact, ""), nil, &out, io.Discard); err != nil {
		t.Fatalf("exactly %d bytes should pass: %v", vm.BuildOutputLimit, err)
	}
	if out.Len() != vm.BuildOutputLimit {
		t.Fatalf("stdout length = %d, want %d", out.Len(), vm.BuildOutputLimit)
	}
	out.Reset()
	over := strings.Repeat("a", vm.BuildOutputLimit)
	if _, err := evalBuildTo(t, body(over, ""), nil, &out, io.Discard); err == nil || !strings.Contains(err.Error(), "64 KiB limit") {
		t.Fatalf("one byte over should fail the budget, got %v", err)
	}
	if out.Len() != 0 {
		t.Fatalf("an over-budget write must not reach the writer: %q", out.String())
	}

	half := strings.Repeat("a", vm.BuildOutputLimit/2-1)
	out.Reset()
	if _, err := evalBuildTo(t, body(half, "    eprint(\""+half+"\")\n"), nil, &out, io.Discard); err != nil {
		t.Fatalf("stdout+stderr at the combined limit should pass: %v", err)
	}
	if out.Len() != vm.BuildOutputLimit/2 {
		t.Fatalf("stdout length = %d, want %d", out.Len(), vm.BuildOutputLimit/2)
	}
}

type failingOutputWriter struct{ err error }

func (w failingOutputWriter) Write([]byte) (int, error) { return 0, w.err }

func TestEvalBuildWriterFailure(t *testing.T) {
	t.Parallel()
	src := `import build from std/build

fn configure(b: build.Builder) -> Void! {
    print("out")
    eprint("err")
}
`
	var errOut bytes.Buffer
	if _, err := evalBuildTo(t, src, nil, failingOutputWriter{errors.New("disk full")}, &errOut); err == nil || !strings.Contains(err.Error(), "write stdout: disk full") {
		t.Fatalf("stdout writer failure = %v", err)
	}
	if _, err := evalBuildTo(t, src, nil, io.Discard, failingOutputWriter{errors.New("disk full")}); err == nil || !strings.Contains(err.Error(), "write stderr: disk full") {
		t.Fatalf("stderr writer failure = %v", err)
	}
}

func TestEvalBuildPanicKeepsEarlierOutput(t *testing.T) {
	t.Parallel()
	src := `import build from std/build

fn configure(b: build.Builder) -> Void! {
    print("before-panic")
    eprint("before-panic-err")
    let o: Option[Int] = None
    let n = o.unwrap()
}
`
	var out, errOut bytes.Buffer
	if _, err := evalBuildTo(t, src, nil, &out, &errOut); err == nil || !strings.Contains(err.Error(), "unwrap on None") {
		t.Fatalf("err = %v", err)
	}
	if out.String() != "before-panic\n" || errOut.String() != "before-panic-err\n" {
		t.Fatalf("stdout=%q stderr=%q", out.String(), errOut.String())
	}
}

func TestEvalBuildInfinitePrintLoopHitsOutputBudget(t *testing.T) {
	t.Parallel()
	src := `import build from std/build

fn configure(b: build.Builder) -> Void! {
    for true {
        print("0123456789")
    }
}
`
	if _, err := evalBuildTo(t, src, nil, io.Discard, io.Discard); err == nil || !strings.Contains(err.Error(), "64 KiB limit") {
		t.Fatalf("infinite print loop = %v", err)
	}
}
