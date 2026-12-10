package driver_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"

	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/driver"
)

const frameFormsKg = `extern(C) {
    fn c_down(d: i32) -> i32
}

export(C) {
    pub fn kg_chain(d: i32) -> i32 {
        if d == 0 {
            None.expect("boom")
        } else {
            unsafe { c_down(d) }
        }
    }
}
`

const frameFormsExeMain = `
print "start"
let r = unsafe { c_down(%d) }
print "after ${r}"
`

const frameFormsPlain = `
print "start"
let o: Int? = None
print "${o.expect("boom")}"
`

const frameFormsHelper = `#include <stdio.h>
int kg_chain(int);
int c_down(int d) {
    int r = kg_chain(d - 1);
    printf("after %d\n", r);
    fflush(stdout);
    return r;
}
`

const frameFormsHost = `#include <dlfcn.h>
#include <stdio.h>
#include <stdlib.h>
#include <unistd.h>
int c_down(int d);
void rt_sys_write(int fd, const char* p, unsigned long n) { (void)!write(fd, p, n); }
int rt_sys_abort(void) { abort(); }
int main(int argc, char** argv) {
    void* h = dlopen(argv[1], RTLD_NOW | RTLD_GLOBAL);
    if (!h) { printf("dlopen: %s\n", dlerror()); return 1; }
    int (*chain)(int) = dlsym(h, "kg_chain");
    printf("start\n");
    fflush(stdout);
    return chain(atoi(argv[2]) - 1);
}
int c_down(int d) {
    static int (*chain)(int);
    if (!chain) chain = dlsym(RTLD_DEFAULT, "kg_chain");
    int r = chain(d - 1);
    printf("after %d\n", r);
    fflush(stdout);
    return r;
}
`

// frameOutcome is what the process did: signalled with SIGABRT, or exited with a code.
func frameOutcome(out string, st *os.ProcessState) string {
	ws := st.Sys().(syscall.WaitStatus)
	switch {
	case ws.Signaled() && ws.Signal() == syscall.SIGABRT:
		return "abort"
	case ws.Exited():
		return "exit " + strconv.Itoa(ws.ExitStatus())
	}
	return "other " + st.String() + out
}

func frameCheck(t *testing.T, form string, depth int, out string, st *os.ProcessState, want string) {
	t.Helper()
	if got := frameOutcome(out, st); got != want {
		t.Errorf("%s at depth %d: %s, want %s\n%s", form, depth, got, want, out)
	}
	if want == "abort" && (strings.Count(out, "panic: boom") != 1 || strings.Contains(out, "after")) {
		t.Errorf("%s at depth %d: the panic must print once and no C frame may resume:\n%s", form, depth, out)
	}
}

// The executable's inline enter/leave and the library's call form count export(C) frames the same way: a panic at depth 0 exits 2, at depth 1 and 3 it aborts.
func TestAotExportFrameFormsAgree(t *testing.T) {
	requireZig(t)
	if runtime.GOOS != "linux" {
		t.Skip("needs dlopen and ELF shared objects")
	}
	for _, depth := range []int{0, 1, 3} {
		src := frameFormsKg + frameFormsPlain
		if depth > 0 {
			src = frameFormsKg + strings.Replace(frameFormsExeMain, "%d", strconv.Itoa(depth), 1)
		}
		root := t.TempDir()
		helper := filepath.Join(root, "helper.c")
		os.WriteFile(helper, []byte(frameFormsHelper), 0o644)
		os.WriteFile(filepath.Join(root, "main.kg"), []byte(src), 0o644)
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
		want := "abort"
		if depth == 0 {
			want = "exit 2"
		}
		frameCheck(t, "inline form", depth, string(out), cmd.ProcessState, want)
	}

	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "mod.kg"), []byte(lazyInitModule+"Embedder { symbol: \"c_down\" }\n"), 0o644)
	os.WriteFile(filepath.Join(root, "main.kg"), []byte(frameFormsKg), 0o644)
	target, err := buildconfig.ParseTarget(testCompiler(), "", "none")
	if err != nil {
		t.Fatal(err)
	}
	std, _ := filepath.Abs("../../../std")
	m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std, Target: target})
	if err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(root, "lib.a")
	var buildErr bytes.Buffer
	if ok, err := driver.BuildWith(m, archive, &buildErr, driver.BuildOptions{Target: target}); err != nil || !ok {
		t.Fatalf("build: %v\n%s", err, buildErr.String())
	}
	cc := testCompiler().CCompiler()
	cc1 := func(args ...string) {
		t.Helper()
		if out, err := exec.Command(cc[0], append(cc[1:], args...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	so := filepath.Join(root, "lib.so")
	cc1("-shared", "-o", so, "-Wl,--whole-archive", archive, "-Wl,--no-whole-archive", "-lm")
	host := filepath.Join(root, "host.c")
	os.WriteFile(host, []byte(frameFormsHost), 0o644)
	hostExe := filepath.Join(root, "host")
	cc1("-rdynamic", "-o", hostExe, host, "-ldl")
	for _, depth := range []int{1, 3} {
		cmd := exec.Command(hostExe, so, strconv.Itoa(depth))
		out, _ := cmd.CombinedOutput()
		frameCheck(t, "call form", depth, string(out), cmd.ProcessState, "abort")
	}
}
