package driver_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/driver"
)

const unboxedHelperC = `#include <stdio.h>
#include <stdlib.h>
#include <stdint.h>
static int on;
static long allocs;
static int64_t seen[16];
static int nseen;
void* __real_malloc(size_t);
void* __real_calloc(size_t, size_t);
void* __real_realloc(void*, size_t);
void* __wrap_malloc(size_t n) { allocs += on; return __real_malloc(n); }
void* __wrap_calloc(size_t a, size_t n) { allocs += on; return __real_calloc(a, n); }
void* __wrap_realloc(void* p, size_t n) { allocs += on; return __real_realloc(p, n); }
void probe_on(unsigned char c) { on = c; }
void report(int64_t v) { if (nseen < 16) seen[nseen++] = v; }
__attribute__((destructor)) static void done(void) {
    printf("allocs=%ld\n", allocs);
    for (int i = 0; i < nseen; i++) printf("%lld\n", (long long)seen[i]);
}
`

const unboxedBlockSrc = `import alloc from std/alloc
import os from std/os

extern(C) {
    @alloc(none)
    fn probe_on(c: u8)
    @alloc(none)
    fn report(v: i64)
}

fn main() {
    let b = alloc.Block.new(5000)
    let a = host.args()
    unsafe {
        probe_on(1)
        report(b.len().toInt() || 0)
        report(a.len().toInt() || 0)
        probe_on(0)
    }
}
`

const unboxedSrc = `extern(C) {
    @alloc(none)
    fn probe_on(c: u8)
    @alloc(none)
    fn report(v: i64)
}

fn big(n: i64) -> i64 {
    let a: i64 = 1 << 40
    let b: i64 = (1 << 62) - 1
    a + b - n
}

fn main() {
    unsafe {
        probe_on(1)
        report(big(0))
        report(big(5000))
        report((1 << 40) + 70000)
        probe_on(0)
    }
}
`

// Under --allocator none an Int outside the small-int cache must never reach the allocator, natively.
func TestStrictProfileIntsDoNotAllocate(t *testing.T) {
	t.Parallel()
	runUnboxed(t, unboxedSrc, "none", "", []string{"allocs=0", "4611687117939015679", "4611687117939010679", "1099511697776", ""})
}

// Block.len above the small-int cache must come back unboxed; the block exists before the counted window.
func TestBlockAndArgsLenDoNotBox(t *testing.T) {
	t.Parallel()
	runUnboxed(t, unboxedBlockSrc, "", "", []string{"allocs=0", "5000", "1", ""})
}

func TestBlockLenDoesNotBox32(t *testing.T) {
	t.Parallel()
	runUnboxed(t, unboxedBlockSrc, "", "x86-linux", []string{"allocs=0", "5000", "1", ""})
}

func runUnboxed(t *testing.T, src, allocator, triple string, want []string) {
	t.Helper()
	requireZig(t)
	var runner []string
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "mod.kg"), []byte("Module {\n    name: \"unboxed\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n"), 0o644)
	os.WriteFile(filepath.Join(root, "main.kg"), []byte(src), 0o644)
	helper := filepath.Join(t.TempDir(), "helper.c")
	os.WriteFile(helper, []byte(unboxedHelperC), 0o644)
	std, _ := filepath.Abs("../../../std")
	target := buildconfig.HostTarget()
	if triple != "" {
		var err error
		if target, err = buildconfig.ParseTarget(testCompiler(), triple, ""); err != nil {
			t.Fatal(err)
		}
		runner = target32Runner(t, "386", "qemu-i386")
	}
	target.Allocator = allocator
	m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std, Target: target})
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(t.TempDir(), "prog")
	var buildErr bytes.Buffer
	flags := []string{helper, "-Wl,--wrap=malloc,--wrap=calloc,--wrap=realloc"}
	ok, err := driver.BuildWith(m, exe, &buildErr, driver.BuildOptions{Target: target, CFlags: flags})
	if err != nil || !ok {
		t.Fatalf("build: %v\n%s", err, buildErr.String())
	}
	out, err := exec.Command(append(runner, exe)[0], append(runner, exe)[1:]...).Output()
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if got, exp := string(out), strings.Join(want, "\n"); got != exp {
		t.Errorf("got %q, want %q", got, exp)
	}
}
