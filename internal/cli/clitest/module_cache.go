package clitest

import (
	"testing"

	"kigumi/internal/cli/session"
	"kigumi/internal/toolchain/module"
)

func LockedCache(t *testing.T, root, key string) string {
	t.Helper()
	lock, err := module.ReadLock(root)
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := lock.Entries[key]
	if !ok {
		t.Fatalf("missing lock entry %s", key)
	}
	dir, err := module.CacheDir(session.CompilerOptions(), entry.Require())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}
