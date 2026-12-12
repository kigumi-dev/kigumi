package driver_test

import (
	"bytes"
	"testing"

	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/driver"
)

// A strict budget sizes the stack of workers and of the driving main thread; a hosted build keeps the default.
func TestWorkerStackFollowsStrictBudget(t *testing.T) {
	t.Parallel()
	profile := func(target buildconfig.Target) driver.RuntimeProfile {
		var stderr bytes.Buffer
		p, ok, err := driver.RuntimeProfileOf(loadTryConstructorModule(t, threadPoolSrc), &stderr, target, nil)
		if err != nil || !ok {
			t.Fatalf("profile: ok=%v err=%v\n%s", ok, err, stderr.String())
		}
		return p
	}
	hosted := buildconfig.HostTarget()
	strict := hosted
	strict.StrictStack, strict.StackBudgetKiB = true, 512
	if p := profile(hosted); hasFlag(p, "KIGUMI_WORKER_STACK_KIB=640") {
		t.Errorf("a hosted build must not size its workers from a budget: %v", p.Flags)
	}
	if p := profile(strict); !hasFlag(p, "KIGUMI_WORKER_STACK_KIB=640") || !hasFlag(p, "KIGUMI_MAIN_STACK_KIB=640") {
		t.Errorf("a 512 KiB strict budget wants a 640 KiB stack for workers and for the main thread that drives tasks: %v", p.Flags)
	}
}
