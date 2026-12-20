package driver_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestRuntimeCUnitContracts builds internal/backend/llgen/runtimegen/runtime/tests/rt_core_test.c and runs it:
// the C runtime has no unit tests of its own, so value ownership, copy, the drop hook, a contained
// panic and an allocator refusal are fixed here rather than only through the AOT corpus. The
// ambient KIGUMI_CFLAGS are added, so the CI sanitizer step exercises this harness under ASan.
func TestRuntimeCUnitContracts(t *testing.T) {
	cc := testCompiler().CCompiler()
	if cc == nil {
		t.Skip("no C compiler")
	}
	rt, _ := filepath.Abs("../../backend/llgen/runtimegen/runtime")
	dir := t.TempDir()
	rtFloat := buildZigFloatObject(t, dir)
	exe := filepath.Join(dir, "rt_core_test")
	build := func(exe string, extra ...string) {
		args := append(append([]string{}, cc[1:]...), "-I"+rt, "-g", "-O1",
			"-DKIGUMI_TASK_CATCH", "-DKIGUMI_FIXED_ARRAY", "-DKIGUMI_UNWIND", "-DKIGUMI_LEAK_CHECK", "-DKIGUMI_FAULT_INJECT", "-DKIGUMI_CAP_TASK_BLOCKING_POOL")
		args = append(args, extra...)
		args = append(args, strings.Fields(os.Getenv("KIGUMI_CFLAGS"))...)
		args = append(args, filepath.Join(rt, "tests", "rt_core_test.c"), filepath.Join(rt, "rt_sys_weak.c"), rtFloat, "-lm", "-o", exe)
		if out, err := exec.Command(cc[0], args...).CombinedOutput(); err != nil {
			t.Fatalf("build %s: %v\n%s", strings.Join(cc, " "), err, out)
		}
	}
	build(exe)
	rcExe := filepath.Join(dir, "rt_core_test_rc")
	build(rcExe, "-DKIGUMI_RC_CHECK")
	runArgs := func(exe string, args, env []string) (string, string, error) {
		cmd := exec.Command(exe, args...)
		cmd.Env = append(os.Environ(), env...)
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		err := cmd.Run()
		return stdout.String(), stderr.String(), err
	}
	run := func(exe, mode string, env []string) (string, string, error) {
		if mode == "" {
			return runArgs(exe, nil, env)
		}
		return runArgs(exe, []string{mode}, env)
	}
	if out, errOut, err := run(exe, "", nil); err != nil || out != "ok\n" {
		t.Fatalf("plain harness: %v\nstdout:\n%s\nstderr:\n%s", err, out, errOut)
	}
	if out, errOut, err := run(exe, "allocfail", []string{"KIGUMI_FAIL_ALLOC_AT=1"}); err != nil || out != "ok\n" {
		t.Fatalf("allocator-refusal harness: %v\nstdout:\n%s\nstderr:\n%s", err, out, errOut)
	}
	for _, e := range []string{exe, rcExe} {
		if out, errOut, err := run(e, "recordfail", []string{"KIGUMI_FAIL_ALLOC_AT=2"}); err != nil || out != "ok\n" {
			t.Fatalf("record field refusal (%s): %v\nstdout:\n%s\nstderr:\n%s", filepath.Base(e), err, out, errOut)
		}
		for _, n := range []int{1, 2, 7, 64} {
			for at := 2; at <= n+3; at++ {
				if out, errOut, err := runArgs(e, []string{"inflatefail", strconv.Itoa(n)}, []string{"KIGUMI_FAIL_ALLOC_AT=" + strconv.Itoa(at)}); err != nil || out != "ok\n" {
					t.Fatalf("fixed array inflate refusal n=%d at=%d (%s): %v\nstdout:\n%s\nstderr:\n%s", n, at, filepath.Base(e), err, out, errOut)
				}
			}
		}
		if out, errOut, err := run(e, "fixedfail", []string{"KIGUMI_FAIL_ALLOC_AT=2"}); err != nil || out != "ok\n" {
			t.Fatalf("fixed array refusal (%s): %v\nstdout:\n%s\nstderr:\n%s", filepath.Base(e), err, out, errOut)
		}
	}
	if out, errOut, err := run(rcExe, "", nil); err != nil || out != "ok\n" {
		t.Fatalf("RC-checked harness: %v\nstdout:\n%s\nstderr:\n%s", err, out, errOut)
	}
}
