package vm

import "testing"

func TestSandboxHostEffects(t *testing.T) {
	for _, key := range []string{
		"proc.Processes.spawn", "proc.Process.wait", "proc.Process.tryWait", "proc.Process.signal",
		"time/core.monotonicNanos", "task.sleepFuture", "time.now", "time.systemTime", "time.sleep",
	} {
		t.Run(key, func(t *testing.T) {
			if !hostEffect(key) {
				t.Errorf("%s must be refused in a sandbox", key)
			}
		})
	}
	for _, key := range []string{"task.yieldNow", "task.currentThreadExecutor", "task.waitAny", "sync.Receiver.recvWait"} {
		if hostEffect(key) {
			t.Errorf("%s must remain available without host effects", key)
		}
	}
}
