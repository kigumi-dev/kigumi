package driver

import (
	"reflect"
	"testing"

	"kigumi/internal/toolchain/module"
	"kigumi/internal/toolchain/native/link"
)

func TestSystemSourceDeclaredFlags(t *testing.T) {
	m := &Module{Links: []module.Link{{Framework: "Cocoa", FrameworkSearch: "/SDK With Space/Frameworks"}}}
	input := NativeInput{Kind: "objcxx", CXXStd: "c++20"}
	flags := []string{"--sysroot", "/SDK With Space", "-I/headers", "-DGUI=1", "-fblocks", "-Wl,--as-needed"}
	got, err := m.systemSourceFlags(input, flags, BuildOptions{SizeMin: true})
	want := []string{"-Os", "-fPIC", "--sysroot", "/SDK With Space", "-I/headers", "-DGUI=1", "-fblocks", "-F/SDK With Space/Frameworks", "-std=c++20"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%q %v, want %q", got, err, want)
	}
	if _, err := m.systemSourceFlags(input, []string{"-flto"}, BuildOptions{}); err == nil {
		t.Fatal("system compiler accepted compiler-specific LTO input")
	}
}

func TestSystemSourceRuntimeLoaderFlag(t *testing.T) {
	loader := &link.SourceIdentity{Path: "/sdk/glibc/lib/ld-linux-x86-64.so.2", Digest: "loader-digest"}
	tool := &link.SourceToolchain{
		RuntimeInputs: []link.SourceIdentity{{Path: "/sdk/cxx runtime/libstdc++.so.6"}},
		RuntimeSearch: []string{"/sdk/cxx runtime"},
		RuntimeLoader: loader,
	}
	m := &Module{NativeInputs: []NativeInput{{Toolchain: tool}}, Links: []module.Link{{Rpath: "/sdk/cxx runtime"}}}
	want := []string{
		"-Xlinker", "--no-as-needed", "/sdk/cxx runtime/libstdc++.so.6",
		"-Xlinker", "--dynamic-linker", "-Xlinker", "/sdk/glibc/lib/ld-linux-x86-64.so.2",
	}
	if got := m.systemRuntimeLinkFlags(); !reflect.DeepEqual(got, want) {
		t.Fatalf("runtime link arguments = %q, want %q", got, want)
	}
	before := nativeInputDigest(m.NativeInputs)
	loader.Path = "/other/ld-linux-x86-64.so.2"
	if nativeInputDigest(m.NativeInputs) == before {
		t.Fatal("runtime loader did not affect native provenance")
	}
}

func TestSystemSourceRuntimeLinkFlags(t *testing.T) {
	tool := &link.SourceToolchain{
		RuntimeInputs: []link.SourceIdentity{{Path: "/sdk/cxx runtime/libstdc++.so.6"}, {Path: "/sdk/unwind/libgcc_s.so.1"}},
		RuntimeSearch: []string{"/sdk/cxx runtime", "/sdk/unwind"},
	}
	m := &Module{
		NativeInputs: []NativeInput{{Toolchain: tool}, {Toolchain: tool}},
		Links:        []module.Link{{Rpath: "$ORIGIN/lib"}, {Rpath: "/sdk/unwind"}},
	}
	want := []string{
		"-Xlinker", "-rpath", "-Xlinker", "$ORIGIN/lib",
		"-Xlinker", "-rpath", "-Xlinker", "/sdk/unwind",
		"-Xlinker", "--no-as-needed",
		"/sdk/cxx runtime/libstdc++.so.6", "/sdk/unwind/libgcc_s.so.1",
		"-Xlinker", "-rpath", "-Xlinker", "/sdk/cxx runtime",
	}
	got := append(m.nativeLinkFlags(), m.systemRuntimeLinkFlags()...)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("runtime link arguments = %q, want %q", got, want)
	}
	before := nativeInputDigest(m.NativeInputs)
	tool.RuntimeSearch = []string{"/other/sdk"}
	if nativeInputDigest(m.NativeInputs) == before {
		t.Fatal("runtime search did not affect native provenance")
	}
}
