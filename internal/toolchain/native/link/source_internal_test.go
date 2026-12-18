package link

import (
	"reflect"
	"testing"

	buildconfig "kigumi/internal/toolchain/config"
)

func TestSourceDependencyNames(t *testing.T) {
	got := sourceMakeDependencies("kigumi_source: /src/a.cpp /sdk/with\\ space/a.h \\\n /sdk/dollar$$/b.h /sdk/hash\\#/c.h\n")
	want := []string{"/src/a.cpp", "/sdk/with space/a.h", "/sdk/dollar$/b.h", "/sdk/hash#/c.h"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%q, want %q", got, want)
	}
}

func TestSourceRuntimeScript(t *testing.T) {
	got, err := sourceRuntimeScript("/* runtime */ GROUP ( libc++.so.1 AS_NEEDED ( -lc++abi -lunwind ) )")
	if err != nil || !reflect.DeepEqual(got, []string{"libc++.so.1", "-lc++abi", "-lunwind"}) {
		t.Fatalf("%v %v", got, err)
	}
}

func TestSourceCompilerTarget(t *testing.T) {
	host := buildconfig.Target{OS: "linux", Arch: "amd64", Sys: "posix"}
	for _, value := range []string{"x86_64-linux-gnu", "x86_64-unknown-linux-gnu"} {
		if !sourceHostMatches(host, value) {
			t.Fatalf("matching target %q rejected", value)
		}
	}
	for _, value := range []string{"x86_64-linux-musl", "aarch64-linux-gnu", "x86_64-w64-mingw32"} {
		if sourceHostMatches(host, value) {
			t.Fatalf("incompatible target %q accepted", value)
		}
	}
}
