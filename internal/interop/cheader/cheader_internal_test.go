package cheader

import (
	"kigumi/internal/devkit/hosttool"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/lang/target"
)

func zigOrSkip(t *testing.T) string {
	t.Helper()
	p, ok := hosttool.ManagedZig(zigHome())
	if !ok {
		t.Skip("no zig")
	}
	return p
}

func writeHeader(t *testing.T, src string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "test.h")
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestImportGeneratesDeclarations covers a struct, an enum, two functions
// and an integer macro: the shapes its own fixture needs.
func TestImportGeneratesDeclarations(t *testing.T) {
	zig := zigOrSkip(t)
	header := writeHeader(t, `
typedef struct Point { int x; int y; } Point;
typedef enum Color { RED = 0, GREEN = 1, BLUE = 2 } Color;
int add(int a, int b);
void greet(const char *name);
#define MAX_ITEMS 64
`)
	res, err := Import(Options{ZigPath: zig, HeaderPath: header, ABI: ABIFor("linux", "amd64"), CacheDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"pub fn add(a: i32, b: i32) -> i32",
		"pub fn greet(name: *const u8)",
		"pub type Point layout(C) = {",
		"pub x i32",
		"pub const RED: u32 = 0",
		"pub const MAX_ITEMS: i32 = 64",
	} {
		if !strings.Contains(res.Source, want) {
			t.Errorf("source missing %q\n--- source ---\n%s", want, res.Source)
		}
	}
	if res.FromCache {
		t.Error("first import should not be a cache hit")
	}
}

// TestImportSkipsUnsupported covers the categories requiring a listed,
// non-silent skip.
func TestImportSkipsUnsupported(t *testing.T) {
	zig := zigOrSkip(t)
	header := writeHeader(t, `
#define SQUARE(x) ((x) * (x))
static inline int inline_add(int a, int b) { return a + b; }
extern int global_counter;
`)
	res, err := Import(Options{ZigPath: zig, HeaderPath: header, ABI: ABIFor("linux", "amd64"), CacheDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(res.Source) != "" {
		t.Errorf("expected nothing importable, got:\n%s", res.Source)
	}
	joined := strings.Join(res.Skipped, "\n")
	for _, name := range []string{"SQUARE", "inline_add", "global_counter"} {
		if !strings.Contains(joined, name) {
			t.Errorf("skip list missing %q:\n%s", name, joined)
		}
	}
}

// TestImportCache checks that a second Import for the same header, zig
// version and target reads the cache instead of invoking zig again.
func TestImportCache(t *testing.T) {
	zig := zigOrSkip(t)
	header := writeHeader(t, "int add(int a, int b);\n")
	cacheDir := t.TempDir()
	calls := 0
	run := func(zigPath, target, headerPath string) ([]byte, error) {
		calls++
		return RunZig(zigPath, target, headerPath)
	}
	opts := Options{ZigPath: zig, HeaderPath: header, ABI: ABIFor("linux", "amd64"), CacheDir: cacheDir, Run: run}
	first, err := Import(opts)
	if err != nil {
		t.Fatal(err)
	}
	if first.FromCache {
		t.Fatal("first import should not be cached")
	}
	callsAfterFirst := calls
	second, err := Import(opts)
	if err != nil {
		t.Fatal(err)
	}
	if !second.FromCache {
		t.Error("second import should be a cache hit")
	}
	if calls != callsAfterFirst {
		t.Errorf("zig invoked again on a cache hit: %d calls, want %d", calls, callsAfterFirst)
	}
	if second.Source != first.Source {
		t.Error("cached source differs from the generated one")
	}
}

// TestImportSkipsBitfieldByValue: by-value use of a
// bitfield-demoted opaque type must be skipped, not emitted (sem's E924).
func TestImportSkipsBitfieldByValue(t *testing.T) {
	zig := zigOrSkip(t)
	header := writeHeader(t, `
struct BitfieldThing {
    unsigned int a : 3;
    unsigned int b : 5;
};
void probe_bitfield(struct BitfieldThing t);
void probe_bitfield_ptr(struct BitfieldThing *t);
int add(int a, int b);
`)
	res, err := Import(Options{ZigPath: zig, HeaderPath: header, ABI: ABIFor("linux", "amd64"), CacheDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.Source, "probe_bitfield(t: BitfieldThing)") {
		t.Errorf("a by-value opaque parameter must not be emitted:\n%s", res.Source)
	}
	for _, want := range []string{
		"pub type BitfieldThing",
		"pub fn probe_bitfield_ptr(t: *mut BitfieldThing)",
		"pub fn add(a: i32, b: i32) -> i32",
	} {
		if !strings.Contains(res.Source, want) {
			t.Errorf("source missing %q\n--- source ---\n%s", want, res.Source)
		}
	}
	joined := strings.Join(res.Skipped, "\n")
	for _, want := range []string{"probe_bitfield", "BitfieldThing", "by value"} {
		if !strings.Contains(joined, want) {
			t.Errorf("skip list missing %q:\n%s", want, joined)
		}
	}
}

func TestImportInvalidatesOnIncludedHeaderChange(t *testing.T) {
	zig := zigOrSkip(t)
	dir := t.TempDir()
	wrapper := filepath.Join(dir, "wrap.h")
	included := filepath.Join(dir, "config.h")
	os.WriteFile(wrapper, []byte("#include \"config.h\"\nint add(int a, int b);\n"), 0o644)
	os.WriteFile(included, []byte("#define BASE_VALUE 1\n"), 0o644)
	opts := Options{ZigPath: zig, HeaderPath: wrapper, ABI: ABIFor("linux", "amd64"), CacheDir: t.TempDir()}
	first, err := Import(opts)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(first.Source, "BASE_VALUE: i32 = 1") {
		t.Fatalf("expected BASE_VALUE from the included header:\n%s", first.Source)
	}
	os.WriteFile(included, []byte("#define BASE_VALUE 2\n"), 0o644)
	second, err := Import(opts)
	if err != nil {
		t.Fatal(err)
	}
	if second.FromCache {
		t.Error("changing an #included header, with the wrapper's own bytes unchanged, must miss the cache")
	}
	if !strings.Contains(second.Source, "BASE_VALUE: i32 = 2") {
		t.Fatalf("expected the updated BASE_VALUE, got a stale hit:\n%s", second.Source)
	}
}

func TestABIFor(t *testing.T) {
	if got := ABIFor("windows", "amd64"); !got.LLP64 {
		t.Error("windows/amd64 should be LLP64")
	}
	if got := ABIFor("linux", "amd64"); got.LLP64 {
		t.Error("linux/amd64 should not be LLP64")
	}
	if got := ABIFor("linux", "arm64"); !got.CharUnsigned {
		t.Error("arm64 should default to unsigned char")
	}
	if got := ABIFor("linux", "amd64"); got.CharUnsigned {
		t.Error("amd64 should default to signed char")
	}
	for _, c := range []struct{ os, arch string }{
		{"linux", "386"}, {"linux", "arm"}, {"wasi", "wasm32"}, {"windows", "amd64"},
	} {
		if got := ABIFor(c.os, c.arch); !got.Long32 {
			t.Errorf("%s/%s: long must be 32-bit", c.os, c.arch)
		}
	}
	for _, c := range []struct{ os, arch string }{
		{"linux", "amd64"}, {"linux", "arm64"}, {"linux", "riscv64"},
	} {
		if got := ABIFor(c.os, c.arch); got.Long32 {
			t.Errorf("%s/%s: long must be 64-bit", c.os, c.arch)
		}
	}
	if got, ok := mapScalar("c_long", ABIFor("linux", "386")); !ok || got != "i32" {
		t.Errorf("c_long on 386 = %q, %v; want i32", got, ok)
	}
	if got, ok := mapScalar("c_long", ABIFor("linux", "amd64")); !ok || got != "i64" {
		t.Errorf("c_long on amd64 = %q, %v; want i64", got, ok)
	}
}

func TestInt128RecordField(t *testing.T) {
	chunk := "pub const Wide = extern struct {\n    tag: u8 = @import(\"std\").mem.zeroes(u8),\n    big: u128 = @import(\"std\").mem.zeroes(u128),\n    neg: i128 = @import(\"std\").mem.zeroes(i128),\n}"
	it := classifyRecord(chunk, map[string]string{}, map[string]bool{}, ABIFor("linux", "amd64"), nil)
	if it.skip != "" || !strings.Contains(it.text, "pub big u128") || !strings.Contains(it.text, "pub neg i128") {
		t.Errorf("amd64 should import 128-bit fields, got skip=%q text=%q", it.skip, it.text)
	}
	it = classifyRecord(chunk, map[string]string{}, map[string]bool{}, ABIFor("linux", "386"), nil)
	if it.skip == "" {
		t.Errorf("a 32-bit target has no __int128 and should skip the record, got %q", it.text)
	}
}

func TestInt128FunctionSignature(t *testing.T) {
	chunk := "pub extern fn sum128(a: i128, b: u128) i128;"
	it := classifyFn(chunk, map[string]string{}, map[string]bool{}, ABIFor("linux", "amd64"), nil)
	if it.skip != "" || it.text != "fn sum128(a: i128, b: u128) -> i128" {
		t.Errorf("amd64 should import a 128-bit signature by value, got skip=%q text=%q", it.skip, it.text)
	}
	it = classifyFn(chunk, map[string]string{}, map[string]bool{}, ABIFor("linux", "386"), nil)
	if it.skip == "" {
		t.Errorf("a 32-bit target has no __int128 to pass by value, got %q", it.text)
	}
}

// TestABIForLayout checks the importer's facts come from the target's C
// model rather than a second per-arch table: plain char's signedness
// follows both the architecture and the OS, and a 32-bit target imports no
// 128-bit value even where its compiler has __int128.
func TestABIForLayout(t *testing.T) {
	if got := ABIForLayout(target.ForArch("linux", "riscv64")); !got.CharUnsigned || got.Long32 || !got.Int128 {
		t.Errorf("riscv64: got %+v, want unsigned char, 64-bit long and __int128", got)
	}
	if ABIForLayout(target.ForArch("wasi", "wasm32")).Int128 {
		t.Error("wasm32 imports no 128-bit value: the checker rejects one on a 32-bit target")
	}
	if got := ABIForLayout(target.ForArch("linux", "arm64")); !got.CharUnsigned || !got.Int128 {
		t.Errorf("linux/arm64: got %+v, want unsigned char and __int128", got)
	}
	if got := ABIForLayout(target.ForArch("windows", "arm64")); got.CharUnsigned {
		t.Errorf("windows/arm64: got %+v, plain char is signed under the Microsoft ABI", got)
	}
	if got := ABIForLayout(target.ForArch("uefi", "amd64")); !got.LLP64 || !got.Long32 || got.CharUnsigned {
		t.Errorf("uefi/amd64: got %+v, want LLP64 with a 32-bit long", got)
	}
	if got := ABIForLayout(target.ForArch("linux", "s390x")); !got.CharUnsigned || got.Long32 || !got.Int128 {
		t.Errorf("s390x: got %+v, want unsigned char, 64-bit long and __int128", got)
	}
	for _, c := range []struct{ os, arch string }{
		{"linux", "amd64"}, {"windows", "amd64"}, {"linux", "arm64"}, {"wasi", "wasm32"}, {"linux", "386"}, {"linux", "arm"},
	} {
		if got, want := ABIFor(c.os, c.arch), ABIForLayout(target.ForArch(c.os, c.arch)); got != want {
			t.Errorf("%s/%s: ABIFor = %+v, ABIForLayout = %+v", c.os, c.arch, got, want)
		}
	}
}
