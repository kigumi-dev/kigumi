package sem_test

import (
	"strings"
	"testing"
)

func TestRetiredNoallocAbiOptionIsRejected(t *testing.T) {
	t.Parallel()
	out := checkArgon(t, "extern(C, noalloc) {\n    fn puts(s: *const u8) -> i32\n}\n").Render()
	if !strings.Contains(out, "E2346") || !strings.Contains(out, "`noalloc` is not an ABI option") {
		t.Fatalf("a retired ABI option must be named:\n%s", out)
	}
}
