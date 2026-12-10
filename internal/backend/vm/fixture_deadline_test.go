package vm_test

import (
	"testing"
	"time"
)

// fixtureDeadline bounds one in-process VM run, so a deadlocked fixture fails its subtest instead of holding the binary until -timeout.
const fixtureDeadline = 25 * time.Minute

// runWithin runs fn on a goroutine of its own; a run past the deadline is left blocked, since the VM cannot interrupt a lane waiting on a lock.
func runWithin[T any](t *testing.T, fn func() T) T {
	t.Helper()
	done := make(chan T, 1)
	go func() { done <- fn() }()
	select {
	case v := <-done:
		return v
	case <-time.After(fixtureDeadline):
		t.Fatalf("the program did not finish within %v", fixtureDeadline)
		panic("unreachable")
	}
}
