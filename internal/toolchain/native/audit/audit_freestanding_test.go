package audit

import (
	"kigumi/internal/devkit/hosttool"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	buildconfig "kigumi/internal/toolchain/config"
)

func freestandingArchive(t *testing.T, src string) (zig, dir string) {
	t.Helper()
	zig, ok := hosttool.ManagedZig(zigHome())
	if !ok {
		t.Skip("needs zig")
	}
	dir = t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.c"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"cc", "-target", "x86_64-freestanding", "-O2", "-c", "a.c", "-o", "a.o"},
		{"ar", "rcs", "lib.a", "a.o"},
	} {
		cmd := exec.Command(zig, args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "ZIG_LOCAL_CACHE_DIR="+filepath.Join(dir, "cache"))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("zig %v: %v\n%s", args, err, out)
		}
	}
	return zig, dir
}

func TestArchiveCopiesTheAllowedSymbols(t *testing.T) {
	zig, dir := freestandingArchive(t, "extern int hal_read(void);\nextern int board_init(void);\nint run(void) { return hal_read() + board_init(); }\n")
	o := buildconfig.CompilerOptions{Cwd: dir}
	allowed := map[string]bool{"hal_read": true}
	before := maps.Clone(allowed)
	if err := Archive(o, []string{zig, "ar"}, "lib.a", "out.a", allowed, []string{"board_init"}); err != nil {
		t.Fatalf("an allowed symbol and an embedder symbol must pass: %v", err)
	}
	if !maps.Equal(allowed, before) {
		t.Fatalf("Archive changed the caller's allowed map: %v", allowed)
	}
	err := Archive(o, []string{zig, "ar"}, "lib.a", "out.a", allowed, nil)
	if err == nil || !strings.Contains(err.Error(), `"board_init"`) || strings.Contains(err.Error(), "hal_read") || !strings.Contains(err.Error(), "out.a") {
		t.Fatalf("without the embedder record only board_init may be missing, quoted under out.a, got %v", err)
	}
}

func auditWasmUvar(v uint64) []byte {
	var out []byte
	for {
		b := byte(v & 0x7f)
		v >>= 7
		if v != 0 {
			b |= 0x80
		}
		out = append(out, b)
		if v == 0 {
			return out
		}
	}
}

func auditWasmName(s string) []byte {
	return append(auditWasmUvar(uint64(len(s))), s...)
}

// auditWasmSymbol builds a wasm object whose linking symbol table holds one
// function symbol. flags chooses binding/undefined bits.
func auditWasmSymbol(flags uint64, name string) []byte {
	rec := []byte{0} // function
	rec = append(rec, auditWasmUvar(flags)...)
	rec = append(rec, auditWasmUvar(0)...) // index
	rec = append(rec, auditWasmName(name)...)
	symtab := append(auditWasmUvar(1), rec...)
	sub := append([]byte{8}, auditWasmUvar(uint64(len(symtab)))...)
	sub = append(sub, symtab...)
	link := append(auditWasmUvar(2), sub...)
	body := append(auditWasmUvar(7), []byte("linking")...)
	body = append(body, link...)
	sec := append([]byte{0}, auditWasmUvar(uint64(len(body)))...)
	sec = append(sec, body...)
	return append([]byte{0, 'a', 's', 'm', 1, 0, 0, 0}, sec...)
}

func TestArchiveLocalSymbolsDoNotSatisfyUndefinedReferences(t *testing.T) {
	if _, err := exec.LookPath("ar"); err != nil {
		t.Skip("needs ar")
	}
	newArchive := func(t *testing.T, memberA, memberB []byte) (buildconfig.CompilerOptions, string) {
		t.Helper()
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "a.o"), memberA, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "b.o"), memberB, 0o644); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("ar", "rcs", "lib.a", "a.o", "b.o")
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("ar: %v\n%s", err, out)
		}
		return buildconfig.CompilerOptions{Cwd: dir}, "lib.a"
	}
	undef := auditWasmSymbol(0x10|0x40, "foo") // undefined global with explicit name

	o, archive := newArchive(t, auditWasmSymbol(2, "foo"), undef) // local definition
	err := Archive(o, []string{"ar"}, archive, "out.a", nil, nil)
	if err == nil || !strings.Contains(err.Error(), `"foo"`) {
		t.Fatalf("a local definition must not satisfy another member's undefined reference, got %v", err)
	}

	for name, flags := range map[string]uint64{"global": 0, "weak": 1} {
		t.Run(name, func(t *testing.T) {
			o, archive := newArchive(t, auditWasmSymbol(flags, "foo"), undef)
			if err := Archive(o, []string{"ar"}, archive, "out.a", nil, nil); err != nil {
				t.Fatalf("a %s definition should satisfy the reference: %v", name, err)
			}
		})
	}
}
