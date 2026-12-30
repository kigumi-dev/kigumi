package link_test

import (
	"bytes"
	"fmt"
	"kigumi/internal/devkit/hosttool"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/native/link"
)

func TestResolveLinkIdentityRejectsThinArchive(t *testing.T) {
	zig, ok := hosttool.ManagedZig(zigHome())
	if !ok {
		t.Skip("Zig compiler and archiver unavailable")
	}
	root := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command(zig, args...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("zig %v: %v\n%s", args, err, out)
		}
	}
	read := func(name string) []byte {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	compile := func(value int) {
		t.Helper()
		write("sample.c", fmt.Sprintf("int sample(void) { return %d; }\n", value))
		run("cc", "-c", "sample.c", "-o", "sample.o")
	}
	resolve := func(name string) (link.LinkIdentity, bool) {
		return link.ResolveLinkIdentity(testCompiler(), link.Library{Name: name, Search: root}, buildconfig.Target{})
	}
	compile(1)
	run("ar", "rcsT", "libsample.a", "sample.o")
	beforeArchive, beforeObject := read("libsample.a"), read("sample.o")
	before, beforeKnown := resolve("sample")
	compile(2)
	if bytes.Equal(beforeObject, read("sample.o")) || !bytes.Equal(beforeArchive, read("libsample.a")) {
		t.Fatal("member update must change the object while leaving the thin archive unchanged")
	}
	after, afterKnown := resolve("sample")
	if beforeKnown || afterKnown {
		t.Errorf("external members cannot use an archive-only identity: before=%+v after=%+v", before, after)
	}
	write("libscript.so", "INPUT ( libsample.a )\n")
	if _, ok := resolve("script"); ok {
		t.Error("a script referencing a thin archive must have unknown identity")
	}
	run("ar", "rcs", "libordinary.a", "sample.o")
	ordinaryBefore, known := resolve("ordinary")
	if !known {
		t.Error("ordinary archive identity must remain supported")
	}
	write("libregularscript.so", "INPUT ( libordinary.a )\n")
	scriptBefore, known := resolve("regularscript")
	if !known {
		t.Error("script referencing an ordinary archive must be supported")
	}
	compile(3)
	run("ar", "rcs", "libordinary.a", "sample.o")
	ordinaryAfter, known := resolve("ordinary")
	if !known || ordinaryBefore.Digest == ordinaryAfter.Digest {
		t.Error("updating an ordinary archive must change its identity")
	}
	scriptAfter, known := resolve("regularscript")
	if !known || scriptBefore.Digest == scriptAfter.Digest {
		t.Error("updating an ordinary archive must change its parent script identity")
	}
}
