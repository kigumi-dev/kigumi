package driver

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNativeDirectorySymlinkContent(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	file := filepath.Join(root, "actual.h")
	if err := os.WriteFile(file, []byte("first"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("actual.h", filepath.Join(root, "alias.h")); err != nil {
		t.Skip(err)
	}
	before, err := nativeDirectoryDigest(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("second"), 0o644); err != nil {
		t.Fatal(err)
	}
	after, err := nativeDirectoryDigest(root)
	if err != nil || before == after {
		t.Fatalf("alias content identity: %v", err)
	}
	if err := os.WriteFile(filepath.Join(outside, "external.h"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "external.h"), filepath.Join(root, "external.h")); err != nil {
		t.Fatal(err)
	}
	if _, err := nativeDirectoryDigest(root); err == nil || !strings.Contains(err.Error(), "self-contained SDK") {
		t.Fatalf("external provider link: %v", err)
	}
}
