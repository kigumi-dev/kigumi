package driver_test

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"kigumi/internal/toolchain/driver"
)

func newTestRepl(t *testing.T) (*driver.Repl, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	root := t.TempDir()
	_, srcFile, _, _ := runtime.Caller(0)
	std := filepath.Join(filepath.Dir(srcFile), "..", "..", "..", "std")
	wd, _ := os.Getwd()
	t.Cleanup(func() { _ = os.Chdir(wd) })
	var out, errOut bytes.Buffer
	r, err := driver.NewRepl(root, driver.ReplOptions{
		Load: driver.LoadOptions{StdRoot: std, Compiler: testCompilerAt(root)},
		Out:  &out,
		Err:  &errOut,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.Close)
	return r, &out, &errOut
}

func TestReplBasicCellSequence(t *testing.T) {
	r, out, errOut := newTestRepl(t)
	res, err := r.Eval("let x = 1", true)
	if err != nil || res.Status != 0 {
		t.Fatalf("let: %+v %v\n%s", res, err, errOut.String())
	}
	res, err = r.Eval("x + 1", true)
	if err != nil || res.Status != 0 || res.Display != "2" {
		t.Fatalf("x+1: %+v %v\n%s", res, err, errOut.String())
	}
	if out.String() != "" {
		t.Fatalf("driver wrote to stdout unexpectedly: %q", out.String())
	}
}

func TestReplDeclarationsAndFailure(t *testing.T) {
	r, _, errOut := newTestRepl(t)
	for _, src := range []string{
		"fn inc(v: Int) -> Int { v + 1 }",
		"type Point = { pub x Int }",
	} {
		res, err := r.Eval(src, true)
		if err != nil || res.Status != 0 {
			t.Fatalf("declaration %q: %+v %v\n%s", src, res, err, errOut.String())
		}
	}
	res, err := r.Eval("inc(41)", true)
	if err != nil || res.Status != 0 || res.Display != "42" {
		t.Fatalf("fn: %+v %v\n%s", res, err, errOut.String())
	}
	res, err = r.Eval("Point { x: 3 }.x", true)
	if err != nil || res.Status != 0 || res.Display != "3" {
		t.Fatalf("type: %+v %v\n%s", res, err, errOut.String())
	}
	res, err = r.Eval("let y = 5", true)
	if err != nil || res.Status != 0 {
		t.Fatalf("let y: %+v %v\n%s", res, err, errOut.String())
	}
	res, err = r.Eval(`fail "boom"`, true)
	if err != nil || res.Status != 1 || !strings.Contains(res.Message, "boom") {
		t.Fatalf("fail: %+v %v\n%s", res, err, errOut.String())
	}
	res, err = r.Eval("y", true)
	if err != nil || res.Status != 0 || res.Display != "5" {
		t.Fatalf("after failure: %+v %v\n%s", res, err, errOut.String())
	}
	// Int is Copy: evaluating it does not consume the binding.
	res, err = r.Eval("y", true)
	if err != nil || res.Status != 0 || res.Display != "5" {
		t.Fatalf("copy binding: %+v %v\n%s", res, err, errOut.String())
	}
	for _, src := range []string{
		"type Res = resource { pub id Int }",
		"fn Res.drop(move self) { () }",
		"let z = Res { id: 7 }",
		"z",
	} {
		res, err = r.Eval(src, true)
		if err != nil || res.Status != 0 {
			t.Fatalf("resource %q: %+v %v\n%s", src, res, err, errOut.String())
		}
	}
	res, err = r.Eval("z", true)
	if err != nil || res.Status != 1 || !strings.Contains(res.Message, "z") {
		t.Fatalf("moved binding should be gone: %+v %v\n%s", res, err, errOut.String())
	}
}

func TestReplPlanAndStatus(t *testing.T) {
	r, out, errOut := newTestRepl(t)
	res, err := r.Eval(`$"false"`, true)
	if err != nil || res.Status != 0 || res.Display != "" {
		t.Fatalf("plan: %+v %v\n%s", res, err, errOut.String())
	}
	res, err = r.Eval(`print "${lastStatus}"`, false)
	if err != nil || res.Status != 0 {
		t.Fatalf("status cell: %+v %v\n%s", res, err, errOut.String())
	}
	if out.String() != "1\n" {
		t.Fatalf("lastStatus stdout = %q", out.String())
	}
}

func TestReplShellOpsAndCompletion(t *testing.T) {
	r, _, errOut := newTestRepl(t)
	dir := t.TempDir()
	res, err := r.Eval(`cd "`+dir+`"`, true)
	if err != nil || res.Status != 0 {
		t.Fatalf("cd: %+v %v\n%s", res, err, errOut.String())
	}
	res, err = r.Eval(`print pwd()`, false)
	if err != nil || res.Status != 0 {
		t.Fatalf("pwd: %+v %v\n%s", res, err, errOut.String())
	}
	res, err = r.Eval(`export KIGUMI_REPL_TEST=yes`, true)
	if err != nil || res.Status != 0 {
		t.Fatalf("export: %+v %v\n%s", res, err, errOut.String())
	}
	res, err = r.Eval(`unset KIGUMI_REPL_TEST`, true)
	if err != nil || res.Status != 0 {
		t.Fatalf("unset: %+v %v\n%s", res, err, errOut.String())
	}
	res, err = r.Eval(`let completeMe = 1`, true)
	if err != nil || res.Status != 0 {
		t.Fatalf("let: %+v %v\n%s", res, err, errOut.String())
	}
	got := r.Completions("comp")
	if len(got) != 1 || got[0] != "completeMe" {
		t.Fatalf("completions = %v", got)
	}
}

func TestReplShadowAndFieldMove(t *testing.T) {
	r, _, errOut := newTestRepl(t)
	if res, err := r.Eval("let x = 1", true); err != nil || res.Status != 0 {
		t.Fatalf("let: %+v %v\n%s", res, err, errOut.String())
	}
	res, err := r.Eval("let x = 2", true)
	if err != nil || res.Status != 1 || !strings.Contains(res.Message, "session binding") {
		t.Fatalf("shadow: %+v %v\n%s", res, err, errOut.String())
	}
	for _, src := range []string{
		"type R = resource { pub v Int }",
		"fn R.drop(move self) { () }",
		"let r = R { v: 9 }",
	} {
		if res, err := r.Eval(src, true); err != nil || res.Status != 0 {
			t.Fatalf("%q: %+v %v\n%s", src, res, err, errOut.String())
		}
	}
	res, err = r.Eval("r.v", true)
	if err != nil || res.Status != 0 || res.Display != "9" {
		t.Fatalf("field read: %+v %v\n%s", res, err, errOut.String())
	}
}

func TestReplRejectsTopLevelBorrow(t *testing.T) {
	r, _, errOut := newTestRepl(t)
	res, err := r.Eval("let x = 1; let r = &x; r", true)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != 1 || !strings.Contains(res.Message, "wrap it in a block") {
		t.Fatalf("top-level borrow = %+v, want status 1 with block guidance\n%s", res, errOut.String())
	}
}

func TestReplShellCompositeBindingsStayRecoverable(t *testing.T) {
	r, _, errOut := newTestRepl(t)
	for _, src := range []string{
		"let p = shell.planNew()",
		"let st = shell.stages(&p)",
		"let f = shell.Filter.Cat",
		`let r = shell.Redir { op: 1, fd: 0, target: "x" }`,
		`let e = shell.PipelineResult { statuses: Array.empty() }`,
	} {
		res, err := r.Eval(src, true)
		if err != nil || res.Status != 0 {
			t.Fatalf("%q: %+v %v\n%s", src, res, err, errOut.String())
		}
	}
	for _, tc := range []struct{ expr, want string }{
		{"st.len()", "0"},
		{"f", "Cat"},
		{"r.target", "x"},
		{"e.statuses.len()", "0"},
	} {
		res, err := r.Eval(tc.expr, true)
		if err != nil || res.Status != 0 || res.Display != tc.want {
			t.Fatalf("%q: %+v %v, want %q\n%s", tc.expr, res, err, tc.want, errOut.String())
		}
	}
	// A failed cell must not strand the session: the composite bindings are
	// still declared with their qualified types and remain readable.
	res, err := r.Eval(`fail "boom"`, true)
	if err != nil || res.Status != 1 || !strings.Contains(res.Message, "boom") {
		t.Fatalf("failure: %+v %v\n%s", res, err, errOut.String())
	}
	res, err = r.Eval("r.target", true)
	if err != nil || res.Status != 0 || res.Display != "x" {
		t.Fatalf("after failure: %+v %v\n%s", res, err, errOut.String())
	}
}

func TestReplFallibleLetReadByLaterCell(t *testing.T) {
	r, out, errOut := newTestRepl(t)
	for _, src := range []string{"fn bad() -> Int! {\n    1\n}\n", "let r = bad()\n"} {
		if res, err := r.Eval(src, false); err != nil || res.Status != 0 {
			t.Fatalf("%q: %+v %v\n%s", src, res, err, errOut.String())
		}
	}
	if res, err := r.Eval(`print "${r || 0}"`, false); err != nil || res.Status != 0 || out.String() != "1\n" {
		t.Fatalf("later cell: %+v %v %q\n%s", res, err, out.String(), errOut.String())
	}
	res, err := r.Eval("fn unread() {\n    let q = bad()\n}\n", false)
	if err != nil || res.Status == 0 || !strings.Contains(res.Message, "E700") {
		t.Fatalf("a let inside a function body must stay rejected: %+v %v", res, err)
	}
}

func TestReplFallibleLetInOneCell(t *testing.T) {
	r, out, errOut := newTestRepl(t)
	src := "fn bad() -> Int! {\n    1\n}\nlet r = bad()\nprint \"${r || 0}\"\n"
	if res, err := r.Eval(src, false); err != nil || res.Status != 0 || out.String() != "1\n" {
		t.Fatalf("one cell: %+v %v %q\n%s", res, err, out.String(), errOut.String())
	}
	res, err := r.Eval("let unread = bad()\n", false)
	if err != nil || res.Status != 0 {
		t.Fatalf("a top-level let is a session binding: %+v %v", res, err)
	}
	for _, src := range []string{"{\n    let q = bad()\n}\n", "let f = () => {\n    let q = bad()\n}\n"} {
		res, err := r.Eval(src, false)
		if err != nil || res.Status == 0 || !strings.Contains(res.Message, "E700") {
			t.Fatalf("a nested let must stay rejected: %q %+v %v", src, res, err)
		}
	}
}

func TestReplPersistedImportWarningIsNeutral(t *testing.T) {
	r, _, errOut := newTestRepl(t)
	if res, err := r.Eval("import unused from std/text", true); err != nil || res.Status != 0 {
		t.Fatalf("import: %+v %v\n%s", res, err, errOut.String())
	}
	res, err := r.Eval("let x: String = 1", true)
	if err != nil || res.Status != 1 {
		t.Fatalf("error cell: %+v %v\n%s", res, err, errOut.String())
	}
	if strings.Contains(res.Message, "no longer builds") {
		t.Fatalf("warning rendered as a broken declaration:\n%s", res.Message)
	}
	if !strings.Contains(res.Message, "warning[W100]") {
		t.Fatalf("missing persisted import warning:\n%s", res.Message)
	}
}

func TestReplShellDetectionControlCells(t *testing.T) {
	r, _, errOut := newTestRepl(t)
	for _, src := range []string{
		"let mut xs = Array.of(1)",
		"xs.push(2)",
		`let text = "sh( shell Plan"`,
		"// sh( shell Plan\nlet n = xs.len()",
		"fn useShell() -> shell.Shell { sh() }",
	} {
		if res, err := r.Eval(src, true); err != nil || res.Status != 0 {
			t.Fatalf("%q: %+v %v\n%s", src, res, err, errOut.String())
		}
	}
}

func TestReplRetainedBindingsStayConsistent(t *testing.T) {
	r, _, errOut := newTestRepl(t)
	for _, src := range []string{"let a = 1", "let b = 2", "let c = 3", "let d = 4", "let sum = a + b + c + d"} {
		if res, err := r.Eval(src, true); err != nil || res.Status != 0 {
			t.Fatalf("%q: %+v %v\n%s", src, res, err, errOut.String())
		}
	}
	for expr, want := range map[string]string{"a": "1", "b": "2", "c": "3", "d": "4", "sum": "10"} {
		res, err := r.Eval(expr, true)
		if err != nil || res.Status != 0 || res.Display != want {
			t.Fatalf("%q: %+v %v, want %q\n%s", expr, res, err, want, errOut.String())
		}
	}
}
