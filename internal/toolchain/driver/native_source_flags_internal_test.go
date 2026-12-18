package driver

import (
	"reflect"
	"testing"

	"kigumi/internal/toolchain/module"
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
