package driver_test

import (
	"os"
	"testing"
	"time"
)

// KIGUMI_TIMING_TESTS=1 turns on the wall-clock and CPU-time bounds: a loaded machine fails them with no regression behind it.
func timingTests() bool { return os.Getenv("KIGUMI_TIMING_TESTS") == "1" && !raceDetector }

// withinBound fails t when took exceeds limit, or only logs it when the timing bounds are off.
func withinBound(t testing.TB, what string, took, limit time.Duration) {
	t.Helper()
	switch {
	case took <= limit:
	case timingTests():
		t.Fatalf("%s took %v, limit %v", what, took, limit)
	default:
		t.Logf("%s took %v, over the %v limit (not enforced without KIGUMI_TIMING_TESTS=1)", what, took, limit)
	}
}
