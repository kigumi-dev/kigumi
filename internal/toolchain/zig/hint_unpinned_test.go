package zig_test

import (
	"strings"
	"testing"

	"kigumi/internal/toolchain/zig"
)

func TestUnpinnedStoreHint(t *testing.T) {
	if got := zig.UnpinnedStoreHint(""); got != "" {
		t.Fatalf("no store root: %q", got)
	}
	root := t.TempDir()
	if got := zig.UnpinnedStoreHint(root); got != "" {
		t.Fatalf("empty store: %q", got)
	}
	installFake(t, root, "0.17.0")
	one := zig.UnpinnedStoreHint(root)
	if !strings.Contains(one, "zig 0.17.0, but") || !strings.Contains(one, "does not use it;") || !strings.HasSuffix(one, "to use it") {
		t.Fatalf("single version hint = %q", one)
	}
	installFake(t, root, "0.9.1")
	got := zig.UnpinnedStoreHint(root)
	if !strings.Contains(got, "0.9.1, 0.17.0") || !strings.Contains(got, `zig: Zig { version: "0.17.0" }`) || !strings.Contains(got, "does not use them;") {
		t.Fatalf("hint = %q", got)
	}
}
