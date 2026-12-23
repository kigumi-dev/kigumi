package cheader

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestImportExplicitIncludeAndDefine(t *testing.T) {
	zig := zigOrSkip(t)
	root, include := t.TempDir(), t.TempDir()
	header := filepath.Join(root, "wrapper.h")
	if err := os.WriteFile(header, []byte("#include <sdk.h>\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(include, "sdk.h"), []byte("#if FEATURE == 6\n#define SDK_VALUE 7\n#else\n#define SDK_VALUE 10\n#endif\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := Options{ZigPath: zig, HeaderPath: header, Root: root, ABI: ABIFor("linux", "amd64"), CacheDir: t.TempDir(), CFlags: []string{"-I" + include, "-DFEATURE=6"}, IncludeRoots: []string{include}}
	first, err := Import(opts)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(first.Source, "SDK_VALUE: i32 = 7") || len(first.Manifest.Argv) < 2 {
		t.Fatalf("%+v", first)
	}
	again, err := Import(opts)
	if err != nil || !again.FromCache {
		t.Fatalf("cache: %+v %v", again, err)
	}
	opts.CFlags[1] = "-DFEATURE=9"
	next, err := Import(opts)
	if err != nil || next.CachePath == first.CachePath || next.FromCache || !strings.Contains(next.Source, "SDK_VALUE: i32 = 10") {
		t.Fatalf("changed define: %+v %v", next, err)
	}
	opts.IncludeRoots = nil
	if _, err := Import(opts); err == nil || !strings.Contains(err.Error(), "outside the module") {
		t.Fatalf("undeclared root: %v", err)
	}
}

func TestImportExplicitSysroot(t *testing.T) {
	zig := zigOrSkip(t)
	root, sdk := t.TempDir(), t.TempDir()
	header := filepath.Join(root, "wrapper.h")
	if err := os.MkdirAll(filepath.Join(sdk, "usr/include"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(header, []byte("#include <sdk_value.h>\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sdk, "usr/include/sdk_value.h"), []byte("#define SDK_VALUE 11\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, flags := range [][]string{
		{"--sysroot", sdk, "-I" + filepath.Join(sdk, "usr/include")},
		{"--sysroot=" + sdk, "-I" + filepath.Join(sdk, "usr/include")},
	} {
		result, err := Import(Options{ZigPath: zig, Target: "x86_64-linux-gnu", HeaderPath: header, Root: root, ABI: ABIFor("linux", "amd64"), CacheDir: t.TempDir(), CFlags: flags, IncludeRoots: []string{sdk}})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(result.Source, "SDK_VALUE: i32 = 11") {
			t.Fatalf("%q: %+v", flags, result)
		}
		if strings.Contains(strings.Join(result.Manifest.Argv, " "), "--sysroot=") {
			t.Fatalf("%q: unsplit sysroot in argv %q", flags, result.Manifest.Argv)
		}
	}
}

func TestNormalizeFlags(t *testing.T) {
	flags := []string{"-I/a", "--sysroot=/sdk dir", "-include-pch=/x", "--sysroot", "/other"}
	got := normalizeFlags(flags)
	want := []string{"-I/a", "--sysroot", "/sdk dir", "-I/sdk dir/usr/include", "-include-pch=/x", "--sysroot", "/other", "-I/other/usr/include"}
	if strings.Join(got, "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("%q, want %q", got, want)
	}
	if flags[1] != "--sysroot=/sdk dir" {
		t.Fatalf("mutated input: %q", flags)
	}
	got = normalizeFlags([]string{"-isysroot", "/sdk", "-I/sdk/usr/include"})
	if strings.Join(got, "\x00") != "-I/sdk/usr/include" {
		t.Fatalf("-isysroot: %q", got)
	}
	if got := normalizeFlags([]string{"-isysroot", "/sdk"}); strings.Join(got, "\x00") != "-I/sdk/usr/include" {
		t.Fatalf("-isysroot alone: %q", got)
	}
	if got := normalizeFlags([]string{"--sysroot=/sdk"}); strings.Join(got, "\x00") != "--sysroot\x00/sdk\x00-I/sdk/usr/include" {
		t.Fatalf("--sysroot alone: %q", got)
	}
}
