package link_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/native/link"
)

func TestResolveLinkIdentityScriptInputs(t *testing.T) {
	root := t.TempDir()
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("libsample.so.1", "binary one")
	write("libextra.a", "archive one")
	write("libnested.so", "INPUT ( libextra.a )\n")
	write("libsample.so", fmt.Sprintf("/* GNU ld script */\nOUTPUT_FORMAT(elf64-x86-64)\nGROUP ( %q AS_NEEDED ( libnested.so ) )\n", filepath.Join(root, "libsample.so.1")))
	resolve := func() string {
		t.Helper()
		id, ok := link.ResolveLinkIdentity(testCompiler(), link.Library{Name: "sample", Search: root}, buildconfig.Target{})
		if !ok {
			t.Fatal("script unresolved")
		}
		return id.Digest
	}
	first := resolve()
	write("libsample.so.1", "binary two")
	second := resolve()
	if first == second {
		t.Fatal("ELF input update was not tracked")
	}
	write("libextra.a", "archive two")
	if second == resolve() {
		t.Fatal("nested AS_NEEDED archive update was not tracked")
	}
	write("libsample.a", "fallback must not hide an unresolved selected script")
	for _, script := range []string{"GROUP ( missing.so )", "INPUT ( libsample.so )", "GROUP ( libsample.so.1 ) UNKNOWN ( file )", "SECTIONS { .data : { *(.data) } }", "SEARCH_DIR ( /tmp ) GROUP ( libsample.so.1 )", "INPUT ( -lextra )"} {
		write("libsample.so", script)
		if _, ok := link.ResolveLinkIdentity(testCompiler(), link.Library{Name: "sample", Search: root}, buildconfig.Target{}); ok {
			t.Fatalf("resolved unsupported script %q", script)
		}
	}
}

func TestResolveLinkIdentityScriptSysroot(t *testing.T) {
	root := t.TempDir()
	host := filepath.Join(t.TempDir(), "same.so")
	if err := os.WriteFile(host, []byte("host library"), 0o644); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(root, host)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("sysroot library"), 0o644); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(root, "libsample.so")
	for _, prefix := range []string{"", "=", "$SYSROOT"} {
		if err := os.WriteFile(script, []byte(fmt.Sprintf("GROUP ( %q )", prefix+host)), 0o644); err != nil {
			t.Fatal(err)
		}
		resolve := func() string {
			t.Helper()
			id, ok := link.ResolveLinkIdentity(testCompiler(), link.Library{Name: "sample", Search: root, Sysroot: root}, buildconfig.Target{})
			if !ok {
				t.Fatal("sysroot script unresolved")
			}
			return id.Digest
		}
		before := resolve()
		if err := os.WriteFile(host, []byte("changed host library "+prefix), 0o644); err != nil {
			t.Fatal(err)
		}
		if before != resolve() {
			t.Fatal("sysroot script hashed host library")
		}
		if err := os.WriteFile(target, []byte("changed sysroot library "+prefix), 0o644); err != nil {
			t.Fatal(err)
		}
		if before == resolve() {
			t.Fatal("sysroot script failed to hash target library")
		}
	}
}

func TestResolveLinkIdentityRelativeScriptSymlink(t *testing.T) {
	root, target := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(target, "libsample.so"), []byte("INPUT ( same.a )"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "same.a"), []byte("script target input"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "same.a"), []byte("selected script input"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(target, "libsample.so"), filepath.Join(root, "libsample.so")); err != nil {
		t.Skip(err)
	}
	if _, ok := link.ResolveLinkIdentity(testCompiler(), link.Library{Name: "sample", Search: root}, buildconfig.Target{}); ok {
		t.Fatal("ambiguous relative script identity accepted")
	}
}
