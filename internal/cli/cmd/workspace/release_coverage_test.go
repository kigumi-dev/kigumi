package workspace

import "testing"

func TestReleaseNativeCoverageDoesNotHideSkippedTests(t *testing.T) {
	native := []releaseTestEvent{{Type: "testPass", ID: "case"}}
	for _, tc := range []struct {
		message string
		native  []releaseTestEvent
		want    bool
	}{
		{"native-only; run with --native", native, true},
		{"suite timeout", native, false},
		{"native-only; run with --native", nil, false},
	} {
		if got := coveredNative([]releaseTestEvent{{Type: "testSkip", ID: "case", Message: tc.message}}, tc.native); got != tc.want {
			t.Fatalf("%s: %v", tc.message, got)
		}
	}
}
