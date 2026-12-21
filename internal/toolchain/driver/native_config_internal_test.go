package driver

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRecordedNativeDirectorySymlinkIdentity(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	header := filepath.Join(outside, "value.h")
	if err := os.WriteFile(header, []byte("first"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "joined")); err != nil {
		t.Skip(err)
	}
	before, err := recordedNativeDirectory(root)
	if err != nil || len(before) != 2 {
		t.Fatalf("%+v %v", before, err)
	}
	if err := os.WriteFile(header, []byte("second"), 0o644); err != nil {
		t.Fatal(err)
	}
	after, err := recordedNativeDirectory(root)
	if err != nil || before[0].Digest == after[0].Digest || before[1].Digest == after[1].Digest {
		t.Fatalf("untracked symlink content: %v", err)
	}
	if err := os.Symlink(root, filepath.Join(outside, "loop")); err != nil {
		t.Fatal(err)
	}
	if _, err := recordedNativeDirectory(root); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("cycle: %v", err)
	}
}
