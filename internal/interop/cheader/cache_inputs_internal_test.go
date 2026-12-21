package cheader

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseMakeDepsEscapes(t *testing.T) {
	out := "api.o: api.h value\\#one.h value$$one.h value\\ one.h back\\\\slash.h \\\r\n  next.h"
	got := parseMakeDeps(out)
	want := []string{"api.h", "value#one.h", "value$one.h", "value one.h", `back\slash.h`, "next.h"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseMakeDeps = %#v, want %#v", got, want)
	}
}

func TestCacheKeyKeepsFileContentMapping(t *testing.T) {
	first := []SourceFile{
		{Path: "/checkout-one/api.h", Rel: "api.h", Sha256: "entry", Entry: true},
		{Path: "/checkout-one/a.h", Rel: "a.h", Sha256: "11"},
		{Path: "/checkout-one/b.h", Rel: "b.h", Sha256: "22"},
	}
	moved := []SourceFile{
		{Path: "/checkout-two/api.h", Rel: "api.h", Sha256: "entry", Entry: true},
		{Path: "/checkout-two/a.h", Rel: "a.h", Sha256: "11"},
		{Path: "/checkout-two/b.h", Rel: "b.h", Sha256: "22"},
	}
	if cacheKey(first, "zig", []string{"translate-c"}, ABI{}) != cacheKey(moved, "zig", []string{"translate-c"}, ABI{}) {
		t.Fatal("moving a checkout changed the cache key")
	}
	swapped := []SourceFile{
		{Path: "/checkout-one/api.h", Rel: "api.h", Sha256: "entry", Entry: true},
		{Path: "/checkout-one/a.h", Rel: "a.h", Sha256: "22"},
		{Path: "/checkout-one/b.h", Rel: "b.h", Sha256: "11"},
	}
	if cacheKey(first, "zig", []string{"translate-c"}, ABI{}) == cacheKey(swapped, "zig", []string{"translate-c"}, ABI{}) {
		t.Fatal("swapping two files' contents reused the cache key")
	}
	renamed := append([]SourceFile(nil), first...)
	renamed[0].Entry = false
	if cacheKey(first, "zig", []string{"translate-c"}, ABI{}) == cacheKey(renamed, "zig", []string{"translate-c"}, ABI{}) {
		t.Fatal("changing the entry flag reused the cache key")
	}
}

func TestClosureSourcesFailsOnUnreadableDependency(t *testing.T) {
	dir := t.TempDir()
	header := filepath.Join(dir, "api.h")
	if err := os.WriteFile(header, []byte("int x;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := closureSources(Options{HeaderPath: header}, []string{filepath.Join(dir, "missing.h")})
	if err == nil || !strings.Contains(err.Error(), "missing.h") {
		t.Fatalf("unreadable dependency must fail the closure, got %v", err)
	}
}

func TestImportCacheKeysOnFileMappingAndEscapedNames(t *testing.T) {
	zig := zigOrSkip(t)
	cacheDir := t.TempDir()
	dir := t.TempDir()
	api := filepath.Join(dir, "api.h")
	a := filepath.Join(dir, "a.h")
	b := filepath.Join(dir, "b.h")
	write := func(path, content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(api, "#define VALUE 11\n#include \"a.h\"\n#undef VALUE\n#define VALUE 22\n#include \"b.h\"\n")
	write(a, "enum { FIRST = VALUE };\n")
	write(b, "enum { SECOND = VALUE };\n")
	opts := Options{ZigPath: zig, HeaderPath: api, Root: dir, ABI: ABIFor("linux", "amd64"), CacheDir: cacheDir}
	first, err := Import(opts)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(first.Source, "FIRST: i32 = 11") || !strings.Contains(first.Source, "SECOND: i32 = 22") {
		t.Fatalf("first import has wrong values:\n%s", first.Source)
	}
	write(a, "enum { SECOND = VALUE };\n")
	write(b, "enum { FIRST = VALUE };\n")
	second, err := Import(opts)
	if err != nil {
		t.Fatal(err)
	}
	if second.FromCache || !strings.Contains(second.Source, "SECOND: i32 = 11") || !strings.Contains(second.Source, "FIRST: i32 = 22") {
		t.Fatalf("swapped file contents reused stale cache: fromCache=%v\n%s", second.FromCache, second.Source)
	}

	escaped := filepath.Join(dir, "value#one.h")
	write(api, "#include \"value#one.h\"\n")
	write(escaped, "#define ESCAPED 101\n")
	third, err := Import(opts)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(third.Source, "ESCAPED: i32 = 101") {
		t.Fatalf("first escaped-name import lacks ESCAPED 101:\n%s", third.Source)
	}
	write(escaped, "#define ESCAPED 202\n")
	fourth, err := Import(opts)
	if err != nil {
		t.Fatal(err)
	}
	if fourth.FromCache || !strings.Contains(fourth.Source, "ESCAPED: i32 = 202") {
		t.Fatalf("escaped include change was cached: fromCache=%v\n%s", fourth.FromCache, fourth.Source)
	}
}
