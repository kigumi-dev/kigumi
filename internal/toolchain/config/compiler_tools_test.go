package config

import (
	"os"
	"path/filepath"
	"testing"

	"kigumi/internal/toolchain/version"
	"kigumi/internal/toolchain/zig/store"
)

func installManagedZig(t *testing.T, home string) string {
	t.Helper()
	root := filepath.Join(home, ".local", "share", "kigumi", "zig")
	st, err := store.Stage(root, version.Zig)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.BinaryPath(st.Dir), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := st.Commit(); err != nil {
		t.Fatal(err)
	}
	return store.BinaryPath(filepath.Join(root, version.Zig))
}

// A zig or clang on the search path is never a C compiler; only the managed
// store's zig is, and the no-CC gate beats it.
func TestCCompilerUsesManagedStoreOnly(t *testing.T) {
	t.Setenv("KIGUMI_TEST_NO_CC", "")
	t.Setenv("XDG_DATA_HOME", "")
	dir := t.TempDir()
	for _, name := range []string{"zig", "clang"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	home := t.TempDir()
	o := CompilerOptions{PathDirs: []string{dir}, Home: home}
	if got := o.CCompiler(); got != nil {
		t.Fatalf("PATH tools were used as the C compiler: %v", got)
	}
	want := installManagedZig(t, home)
	if got := o.CCompiler(); len(got) != 2 || got[0] != want || got[1] != "cc" {
		t.Fatalf("CCompiler = %v, want [%s cc]", got, want)
	}
	t.Setenv("KIGUMI_TEST_NO_CC", "1")
	if got := o.CCompiler(); got != nil {
		t.Fatalf("KIGUMI_TEST_NO_CC still found %v", got)
	}
}
