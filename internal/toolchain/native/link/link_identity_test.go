package link_test

import (
	"os"
	"path/filepath"
	"testing"

	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/native/link"
)

func TestIsHostTarget(t *testing.T) {
	if !link.IsHostTarget(testCompiler(), buildconfig.Target{}) {
		t.Error("the zero Target should count as host")
	}
	if !link.IsHostTarget(testCompiler(), buildconfig.HostTarget()) {
		t.Error("HostTarget() should count as host")
	}
	if link.IsHostTarget(testCompiler(), buildconfig.Target{Triple: "x86_64-freestanding"}) {
		t.Error("an explicit Triple should not count as host")
	}
}

func TestResolveLinkIdentitySearchPath(t *testing.T) {
	dir := t.TempDir()
	lib := filepath.Join(dir, "libfoo.so")
	if err := os.WriteFile(lib, []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	id, ok := link.ResolveLinkIdentity(testCompiler(), link.Library{Name: "foo", Search: dir}, buildconfig.Target{})
	if !ok {
		t.Fatalf("expected foo to resolve from %s", dir)
	}
	if id.ResolvedPath != lib {
		t.Errorf("ResolvedPath = %q, want %q", id.ResolvedPath, lib)
	}
	if id.Digest == "" {
		t.Error("expected a non-empty digest")
	}

	os.WriteFile(lib, []byte("two"), 0o644)
	id2, ok := link.ResolveLinkIdentity(testCompiler(), link.Library{Name: "foo", Search: dir}, buildconfig.Target{})
	if !ok || id2.Digest == id.Digest {
		t.Errorf("changing the library's bytes should change its digest: before=%s after=%s", id.Digest, id2.Digest)
	}
}

func TestResolveLinkIdentityUnresolved(t *testing.T) {
	if _, ok := link.ResolveLinkIdentity(testCompiler(), link.Library{Name: "kigumi_test_definitely_missing_xyz"}, buildconfig.Target{}); ok {
		t.Error("a library absent from every search directory should not resolve")
	}
	if _, ok := link.ResolveLinkIdentity(testCompiler(), link.Library{Name: "m"}, buildconfig.Target{Triple: "x86_64-freestanding"}); ok {
		t.Error("a non-host Target should not resolve against this host's search list")
	}
}

func TestResolveLinkIdentityRelativeSearch(t *testing.T) {
	cwd := t.TempDir()
	libDir := filepath.Join(cwd, "libs")
	if err := os.MkdirAll(libDir, 0o755); err != nil {
		t.Fatal(err)
	}
	lib := filepath.Join(libDir, "libfoo.so")
	if err := os.WriteFile(lib, []byte("relative"), 0o644); err != nil {
		t.Fatal(err)
	}
	o := testCompiler()
	o.Cwd = cwd
	id, ok := link.ResolveLinkIdentity(o, link.Library{Name: "foo", Search: "libs"}, buildconfig.Target{})
	if !ok {
		t.Fatal("relative Search should resolve against CompilerOptions.Cwd")
	}
	if id.ResolvedPath != lib {
		t.Errorf("ResolvedPath = %q, want %q", id.ResolvedPath, lib)
	}
	if id.Digest == "" {
		t.Error("expected a non-empty digest")
	}
}

func TestIsHostTargetSysNone(t *testing.T) {
	host := buildconfig.HostTarget()
	if link.IsHostTarget(testCompiler(), buildconfig.Target{OS: host.OS, Arch: host.Arch, Sys: "none"}) {
		t.Error("a --sys none target must not use the host link search path")
	}
	if !link.IsHostTarget(testCompiler(), buildconfig.Target{OS: host.OS, Arch: host.Arch, Sys: "posix"}) {
		t.Error("a hosted target with matching OS/arch should remain host-linkable")
	}
	if link.IsHostTarget(testCompiler(), buildconfig.Target{Triple: "x86_64-linux-none"}) {
		t.Error("a bare triple is not host-linkable")
	}
}
