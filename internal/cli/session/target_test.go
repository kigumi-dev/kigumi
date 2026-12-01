package session

import (
	"strings"
	"testing"
)

// TestTargetRejectsBudgetWithHostedGrowable covers the explicit default
// profile: a numeric budget only means something under strict, so asking for
// it under hosted-growable must be a rejected value, not silently ignored.
func TestTargetRejectsBudgetWithHostedGrowable(t *testing.T) {
	s := Session{StackProfile: "hosted-growable", StackBudgetKiB: 64}
	if _, err := s.Target(); err == nil || !strings.Contains(err.Error(), "requires --stack-profile strict") {
		t.Fatalf("budget with hosted-growable: err=%v", err)
	}
}
