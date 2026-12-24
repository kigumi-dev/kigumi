package driver_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/driver"
)

const weakOrderModule = `Module {
    name: "weakorder"
}
Toolchain { kigumi: Kigumi { version: ">=0.1" } }
Source { c: "strong.c" }
`

const weakOrderMain = `export(C) {
    pub fn weak_order_marker() -> i32 { 1 }
}
`

const weakOrderStrong = `int rt_sys_close(int fd) { return fd + 42; }
`

const weakOrderHarness = `extern int rt_sys_close(int fd);
extern long rt_sys_yield(void);
int main(void) {
    return rt_sys_close(0) == 42 && rt_sys_yield() == 0 ? 0 : 1;
}
`

// rt_sys_close is defined weakly in rt_sys_weak.c and strongly by the Source C file:
// the strong definition must resolve from the archive even though the weak file is
// a runtime input. rt_sys_yield, only weak-defined, must still resolve weak with
// rt_sys_weak.c last. A weak member listed first would satisfy rt_sys_close instead.
func TestBuildArchiveResolvesStrongRuntimeOverrideBeforeWeakFallback(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX executable")
	}
	requireZig(t)
	root := t.TempDir()
	for name, text := range map[string]string{
		"mod.kg":    weakOrderModule,
		"main.kg":   weakOrderMain,
		"strong.c":  weakOrderStrong,
		"harness.c": weakOrderHarness,
	} {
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
	archive := filepath.Join(root, "weakorder.a")
	var buildErr bytes.Buffer
	if ok, err := driver.BuildWith(m, archive, &buildErr, driver.BuildOptions{Target: target}); err != nil || !ok {
		t.Fatalf("build: %v\n%s", err, buildErr.String())
	}
	exe := filepath.Join(root, "harness")
	cc := testCompiler().CCompiler()
	args := append(append([]string{}, cc[1:]...), filepath.Join(root, "harness.c"), archive, "-o", exe)
	if out, err := exec.Command(cc[0], args...).CombinedOutput(); err != nil {
		t.Fatalf("link harness: %v\n%s", err, out)
	}
	if out, err := exec.Command(exe).CombinedOutput(); err != nil {
		t.Fatalf("run harness: %v\n%s", err, out)
	}
}
