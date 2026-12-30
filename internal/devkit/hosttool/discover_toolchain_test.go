package hosttool

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDiscoverToolchainIgnoresPath(t *testing.T) {
	t.Setenv("KIGUMI_TEST_NO_CC", "")
	t.Setenv("KIGUMI_CC", "")
	home := t.TempDir()
	dir := t.TempDir()
	for _, name := range []string{"zig", "clang"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
	if got := DiscoverToolchain(home); got.Zig || got.Clang {
		t.Fatalf("DiscoverToolchain = %+v, want none: PATH tools do not count", got)
	}
	if name, _, ok := CCompiler(home); ok {
		t.Fatalf("CCompiler named %q from PATH", name)
	}
}

func TestNoCCompilerEnvHidesToolchain(t *testing.T) {
	t.Setenv("KIGUMI_TEST_NO_CC", "")
	home := t.TempDir()
	cc := filepath.Join(t.TempDir(), "clang")
	if err := os.WriteFile(cc, []byte("#!/bin/sh\necho clang version 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KIGUMI_CC", cc)
	if got := DiscoverToolchain(home); !got.Clang {
		t.Fatalf("DiscoverToolchain = %+v, want KIGUMI_CC found before the gate", got)
	}
	if name, _, ok := CCompiler(home); !ok || name != "clang" {
		t.Fatalf("CCompiler = %q, %v", name, ok)
	}
	t.Setenv("KIGUMI_TEST_NO_CC", "1")
	if got := DiscoverToolchain(home); got.Zig || got.Clang {
		t.Fatalf("DiscoverToolchain = %+v, want none under KIGUMI_TEST_NO_CC", got)
	}
	if name, _, ok := CCompiler(home); ok {
		t.Fatalf("CCompiler named %q under KIGUMI_TEST_NO_CC", name)
	}
}
