package driver_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"kigumi/internal/toolchain/driver"
)

const boundaryHelper = `#include <stdio.h>
#include <stdlib.h>
int kg_boundary_panic(int);
int kg_boundary_ok(int);
static void at_exit(void) { printf("atexit ran\n"); fflush(stdout); }
int call_boundary(int x) {
    atexit(at_exit);
    printf("before\n");
    fflush(stdout);
    int r = x == 0 ? kg_boundary_ok(x) : kg_boundary_panic(x);
    printf("after %d\n", r);
    fflush(stdout);
    return r;
}
`

const boundaryDecls = `type Res = resource {
    pub id Int
}

fn Res.drop(move self) {
    print "drop ${self.id}"
}

extern(C) {
    fn call_boundary(x: i32) -> i32
}

export(C) {
    pub fn kg_boundary_panic(x: i32) -> i32 {
        None.expect("boundary panic: ${x}")
    }

    pub fn kg_boundary_ok(x: i32) -> i32 {
        x + 7
    }
}
`

const boundaryMain = boundaryDecls + `
print "start"
let r = Res { id: 1 }
let v = unsafe { call_boundary(5) }
print "unreachable ${v}"
`

const boundaryTask = `import task from std/task

` + boundaryDecls + `
async fn worker(x: i32) -> Int {
    let r = Res { id: 2 }
    let v = unsafe { call_boundary(x) }
    print "returned ${v}"
    0
}

async fn root() -> Int {
    let t = task.spawn(worker(5))
    await t
}

print "start"
let ex = task.currentThreadExecutor()
print "${ex.runToCompletion(root())}"
`

const boundaryCallbackOK = boundaryDecls + `
print "start"
let r = Res { id: 1 }
let v = unsafe { call_boundary(0) }
print "returned ${v}"
`

func runBoundary(t *testing.T, src string) (string, *os.ProcessState) {
	t.Helper()
	return runBoundaryWith(t, src, boundaryHelper)
}

func runBoundaryWith(t *testing.T, src, cHelper string) (string, *os.ProcessState) {
	t.Helper()
	if testCompiler().CCompiler() == nil {
		t.Skip("no C compiler")
	}
	root := t.TempDir()
	helper := filepath.Join(root, "helper.c")
	for path, text := range map[string]string{helper: cHelper, filepath.Join(root, "main.kg"): src} {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("KIGUMI_CFLAGS", helper)
	std, _ := filepath.Abs("../../../std")
	m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std})
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(root, "prog")
	if ok, err := testBuild(m, exe, os.Stderr); err != nil || !ok {
		t.Fatalf("build: %v", err)
	}
	cmd := exec.Command(exe)
	out, _ := cmd.CombinedOutput()
	return string(out), cmd.ProcessState
}

func wantAbort(t *testing.T, out string, st *os.ProcessState) {
	t.Helper()
	ws, ok := st.Sys().(syscall.WaitStatus)
	if !ok || !ws.Signaled() || ws.Signal() != syscall.SIGABRT {
		t.Errorf("want death by SIGABRT, got %v\n%s", st, out)
	}
	if !strings.Contains(out, "before\n") || !strings.Contains(out, "panic: boundary panic: 5") {
		t.Errorf("missing the C caller's pre-call output or the panic message:\n%s", out)
	}
	for _, bad := range []string{"after", "drop", "atexit ran", "unreachable", "returned"} {
		if strings.Contains(out, bad) {
			t.Errorf("%q appeared: the panic crossed the C frame or ran cleanup:\n%s", bad, out)
		}
	}
}

// A panic in an export(C) body ends the process by abort on the main task: no C continuation, no drop, no atexit handler.
func TestAotExportPanicAborts(t *testing.T) {
	out, st := runBoundary(t, boundaryMain)
	wantAbort(t, out, st)
}

// The same in a spawned task, which used to jump over the C frame with a longjmp and run the drops.
func TestAotExportPanicAbortsInSpawnedTask(t *testing.T) {
	out, st := runBoundary(t, boundaryTask)
	wantAbort(t, out, st)
}

func TestAotExportCallbackWithoutPanicIsUnaffected(t *testing.T) {
	out, st := runBoundary(t, boundaryCallbackOK)
	if !st.Success() {
		t.Fatalf("want exit 0, got %v\n%s", st, out)
	}
	want := "start\nbefore\nafter 7\nreturned 7\ndrop 1\natexit ran\n"
	if out != want {
		t.Errorf("output:\n%s\nwant:\n%s", out, want)
	}
}

const boundaryLongjmpHelper = `#include <setjmp.h>
static jmp_buf jb;
int kg_cb(int);
void c_throw(void) { longjmp(jb, 1); }
int c_try(int x) {
    if (setjmp(jb) == 0) return kg_cb(x);
    return -1;
}
`

const boundaryLongjmpMain = `extern(C) {
    fn c_try(x: i32) -> i32
    fn c_throw()
}

export(C) {
    pub fn kg_cb(x: i32) -> i32 {
        unsafe { c_throw() }
        x
    }
}

print "start"
let v = unsafe { c_try(1) }
print "longjmp returned ${v}"
let o: Int? = None
print "${o.expect("plain panic after the longjmp")}"
`

// A C longjmp out of a callback is outside the model: it skips the wrapper's exit, so the count stays raised and a later panic aborts.
func TestAotExportLongjmpOutLeavesFrameCountRaised(t *testing.T) {
	out, st := runBoundaryWith(t, boundaryLongjmpMain, boundaryLongjmpHelper)
	ws, ok := st.Sys().(syscall.WaitStatus)
	if !ok || !ws.Signaled() || ws.Signal() != syscall.SIGABRT || !strings.Contains(out, "longjmp returned -1") || !strings.Contains(out, "panic: plain panic after the longjmp") {
		t.Errorf("want SIGABRT after the longjmp, got %v\n%s", st, out)
	}
}
