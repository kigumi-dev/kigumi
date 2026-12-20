package driver_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/driver"
)

const lazyInitModule = `Module {
    name: "lazyinit"
}
Toolchain { kigumi: Kigumi { version: ">=0.1" } }
`

const lazyInitSrc = `type Pt = {
    pub x Int
    pub y Int
}

fn mkPt() -> Pt {
    Pt { x: 65540, y: 3 }
}

static ORIGIN: Pt = comptime mkPt()
static LABEL: String = "kigumi"

export(C) {
    pub fn kg_width() -> i64 {
        ORIGIN.x
    }

    pub fn kg_literal() -> i64 {
        let xs = Array.of(65540, 2, 3)
        xs[0] + xs[1]
    }

    pub fn kg_names() -> i64 {
        if LABEL == "kigumi" { 8 } else { 0 }
    }
}
`

const lazyInitCaller = `#include <dlfcn.h>
#include <stdio.h>
#include <pthread.h>

static long (*fn_width)(void);
static long (*fn_literal)(void);
static long (*fn_names)(void);

static void* worker(void* arg) {
    (void)arg;
    return (void*)fn_literal();
}

int main(int argc, char** argv) {
    (void)argc;
    void* h = dlopen(argv[1], RTLD_NOW);
    if (!h) { printf("dlopen: %s\n", dlerror()); return 1; }
    fn_width = dlsym(h, "kg_width");
    fn_literal = dlsym(h, "kg_literal");
    fn_names = dlsym(h, "kg_names");
    if (!fn_width || !fn_literal || !fn_names) { printf("dlsym failed\n"); return 1; }
    pthread_t th[4];
    for (int i = 0; i < 4; i++) pthread_create(&th[i], 0, worker, 0);
    for (int i = 0; i < 4; i++) {
        void* r;
        pthread_join(th[i], &r);
        if ((long)r != 65542) { printf("thread %d literal %ld\n", i, (long)r); return 1; }
    }
    printf("width=%ld literal=%ld names=%ld\n", fn_width(), fn_literal(), fn_names());
    return 0;
}
`

// An archive with no entry, wrapped into a shared library by hand, has no caller of main to initialize it: the first export(C) call does.
func TestExportInitializesEntrylessArchive(t *testing.T) {
	t.Parallel()
	requireZig(t)
	if runtime.GOOS != "linux" {
		t.Skip("needs dlopen and ELF shared objects")
	}
	root := t.TempDir()
	files := map[string]string{"mod.kg": lazyInitModule, "main.kg": lazyInitSrc, "caller.c": lazyInitCaller}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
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
	so := filepath.Join(root, "lib.so")
	run := func(args ...string) string {
		t.Helper()
		out, err := exec.Command(cc[0], append(cc[1:], args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	run("-shared", "-o", so, "-Wl,--whole-archive", archive, "-Wl,--no-whole-archive", "-lm")
	exe := filepath.Join(root, "caller")
	run("-o", exe, filepath.Join(root, "caller.c"), "-ldl", "-lpthread")
	out, err := exec.Command(exe, so).CombinedOutput()
	if err != nil {
		t.Fatalf("caller: %v\n%s", err, out)
	}
	if got, want := strings.TrimSpace(string(out)), "width=65540 literal=65542 names=8"; got != want {
		t.Errorf("exports before any explicit init returned %q, want %q", got, want)
	}
}

const lazyInitTwoCaller = `#include <dlfcn.h>
#include <stdio.h>

int main(int argc, char** argv) {
    (void)argc;
    void* a = dlopen(argv[1], RTLD_NOW | RTLD_GLOBAL);
    void* b = dlopen(argv[2], RTLD_NOW | RTLD_GLOBAL);
    if (!a || !b) { printf("dlopen: %s\n", dlerror()); return 1; }
    long (*fa)(void) = dlsym(a, "kg_width");
    long (*fb)(void) = dlsym(b, "kg_width_b");
    printf("a=%ld b=%ld\n", fa(), fb());
    return 0;
}
`

// Two entry-less libraries in one symbol scope each initialize themselves: the once state belongs to the artifact.
func TestExportInitializesEachEntrylessLibrary(t *testing.T) {
	t.Parallel()
	requireZig(t)
	if runtime.GOOS != "linux" {
		t.Skip("needs dlopen and ELF shared objects")
	}
	root := t.TempDir()
	cc := testCompiler().CCompiler()
	target, err := buildconfig.ParseTarget(testCompiler(), "", "none")
	if err != nil {
		t.Fatal(err)
	}
	std, _ := filepath.Abs("../../../std")
	cc1 := func(args ...string) {
		t.Helper()
		if out, err := exec.Command(cc[0], append(cc[1:], args...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	var libs []string
	for _, name := range []string{"a", "b"} {
		dir := filepath.Join(root, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		src := strings.Replace(lazyInitSrc, "kg_width", "kg_width_"+name, 1)
		if name == "a" {
			src = lazyInitSrc
		}
		src = strings.ReplaceAll(src, "kg_literal", "kg_literal_"+name)
		src = strings.ReplaceAll(src, "kg_names", "kg_names_"+name)
		for file, text := range map[string]string{"mod.kg": strings.Replace(lazyInitModule, "lazyinit", "lazyinit"+name, 1), "main.kg": src} {
			if err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		m, err := driver.LoadModule(dir, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std, Target: target})
		if err != nil {
			t.Fatal(err)
		}
		archive := filepath.Join(dir, "lib.a")
		var buildErr bytes.Buffer
		if ok, err := driver.BuildWith(m, archive, &buildErr, driver.BuildOptions{Target: target}); err != nil || !ok {
			t.Fatalf("build %s: %v\n%s", name, err, buildErr.String())
		}
		so := filepath.Join(dir, "lib"+name+".so")
		cc1("-shared", "-o", so, "-Wl,--whole-archive", archive, "-Wl,--no-whole-archive", "-lm")
		libs = append(libs, so)
	}
	caller := filepath.Join(root, "caller.c")
	if err := os.WriteFile(caller, []byte(lazyInitTwoCaller), 0o644); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(root, "caller")
	cc1("-o", exe, caller, "-ldl")
	out, err := exec.Command(exe, libs...).CombinedOutput()
	if err != nil {
		t.Fatalf("caller: %v\n%s", err, out)
	}
	if got, want := strings.TrimSpace(string(out)), "a=65540 b=65540"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

const lazyInitRaceCaller = `#define _GNU_SOURCE
#include <dlfcn.h>
#include <pthread.h>
#include <stdio.h>
#include <unistd.h>

void rt_sys_write(int fd, const char* p, unsigned long n) { (void)!write(fd, p, n); }
int rt_sys_abort(void) { _exit(134); }
static volatile int init_done;
void rt_sys_stack_guard(void) { usleep(300000); init_done = 1; }

static long (*fn)(void);
static pthread_barrier_t gate;

static void* worker(void* arg) {
    (void)arg;
    pthread_barrier_wait(&gate);
    long v = fn();
    return init_done ? (void*)v : (void*)-1L;
}

int main(int argc, char** argv) {
    (void)argc;
    void* h = dlopen(argv[1], RTLD_NOW);
    if (!h) { printf("dlopen: %s\n", dlerror()); return 1; }
    fn = dlsym(h, "kg_literal");
    pthread_t th[4];
    pthread_barrier_init(&gate, 0, 4);
    for (int i = 0; i < 4; i++) pthread_create(&th[i], 0, worker, 0);
    for (int i = 0; i < 4; i++) {
        void* r;
        pthread_join(th[i], &r);
        if ((long)r != 65542) { printf("thread %d got %ld (init_done must be set before any export returns)\n", i, (long)r); return 1; }
    }
    printf("all threads waited for the init\n");
    return 0;
}
`

// A thread that loses the first-call race waits for a slow initializer instead of running on a half-built runtime.
func TestExportWaitsForSlowInit(t *testing.T) {
	t.Parallel()
	requireZig(t)
	if runtime.GOOS != "linux" {
		t.Skip("needs dlopen and ELF shared objects")
	}
	root := t.TempDir()
	for name, text := range map[string]string{"mod.kg": lazyInitModule, "main.kg": lazyInitSrc, "caller.c": lazyInitRaceCaller} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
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
	exe := filepath.Join(root, "caller")
	cc1("-rdynamic", "-o", exe, filepath.Join(root, "caller.c"), "-ldl", "-lpthread")
	out, err := exec.Command(exe, so).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "all threads waited") {
		t.Fatalf("caller: %v\n%s", err, out)
	}
}

// The once state's layout must give 4-byte atomics on 32-bit x86, or the guard needs libatomic symbols the audit rejects.
func TestEntrylessArchivePassesAuditOnX86(t *testing.T) {
	requireZig(t)
	for _, c := range []struct{ triple, sys string }{{"x86-freestanding", ""}, {"x86-linux", "none"}} {
		t.Run(c.triple+c.sys, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			for name, text := range map[string]string{"mod.kg": lazyInitModule, "main.kg": lazyInitSrc} {
				if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			target, err := buildconfig.ParseTarget(testCompiler(), c.triple, c.sys)
			if err != nil {
				t.Fatal(err)
			}
			std, _ := filepath.Abs("../../../std")
			m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std, Target: target})
			if err != nil {
				t.Fatal(err)
			}
			var buildErr bytes.Buffer
			if ok, err := driver.BuildWith(m, filepath.Join(root, "lib.a"), &buildErr, driver.BuildOptions{Target: target}); err != nil || !ok {
				t.Fatalf("build: %v\n%s", err, buildErr.String())
			}
		})
	}
}
