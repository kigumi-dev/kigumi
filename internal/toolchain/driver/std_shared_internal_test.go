package driver

import (
	"errors"
	"testing"
)

func TestFailedStdParseIsNotCached(t *testing.T) {
	calls := 0
	build := func() *sharedStd {
		calls++
		if calls == 1 {
			return &sharedStd{failed: errors.New("read failed")}
		}
		return &sharedStd{}
	}
	if got := getSharedStd("k-failed", build); got.failed == nil {
		t.Fatal("the failure did not reach the caller")
	}
	if got := getSharedStd("k-failed", build); got.failed != nil || calls != 2 {
		t.Fatalf("the failed parse stayed cached (calls %d)", calls)
	}
}
