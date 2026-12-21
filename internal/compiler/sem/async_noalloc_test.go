package sem_test

import (
	"strings"
	"testing"
)

func TestAsyncNoallocDiagnostic(t *testing.T) {
	t.Parallel()
	bad := checkArgon(t, "async noalloc fn task() {}\n")
	out := bad.Render()
	for _, want := range []string{"E917", "`async` and `noalloc` cannot be combined", "remove `noalloc`", "drop `async`"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "not supported") {
		t.Fatalf("diagnostic claims async is unsupported:\n%s", out)
	}
	good := checkArgon(t, "async fn task() {}\n")
	if good.HasErrors() {
		t.Fatalf("plain async must check:\n%s", good.Render())
	}
}
