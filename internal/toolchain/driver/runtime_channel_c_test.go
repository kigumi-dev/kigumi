package driver_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRuntimeChannelCleanupContracts(t *testing.T) {
	cc := testCompiler().CCompiler()
	if cc == nil {
		t.Skip("no C compiler")
	}
	rt, _ := filepath.Abs("../../backend/llgen/runtimegen/runtime")
	dir := t.TempDir()
	rtFloat := buildZigFloatObject(t, dir)
	exe := filepath.Join(dir, "rt_channel_test")
	args := append(append([]string{}, cc[1:]...), "-I"+rt, "-g", "-O1", "-pthread",
		"-DKIGUMI_TASK_CATCH", "-DKIGUMI_FIXED_ARRAY", "-DKIGUMI_CAP_TASK_EXECUTOR", "-DKIGUMI_CAP_TASK_THREADS",
		"-DKIGUMI_UNWIND", "-DKIGUMI_LEAK_CHECK", "-DKIGUMI_FAULT_INJECT",
		filepath.Join(rt, "tests", "rt_channel_test.c"), filepath.Join(rt, "rt_sys_weak.c"), rtFloat, "-lm", "-o", exe)
	args = append(args, strings.Fields(os.Getenv("KIGUMI_CFLAGS"))...)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if out, err := exec.CommandContext(ctx, cc[0], args...).CombinedOutput(); err != nil {
		t.Fatalf("compile: %v\n%s", err, out)
	}
	if out, err := exec.CommandContext(ctx, exe).CombinedOutput(); err != nil || string(out) != "ok\n" {
		t.Fatalf("runtime contracts: %v\n%s", err, out)
	}
}
