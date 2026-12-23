package build

import (
	"slices"
	"testing"

	"kigumi/internal/toolchain/driver"
)

func TestNativePackageSummary(t *testing.T) {
	got := nativeLines(map[string]driver.BuildReport{
		"b": {NativeInputs: []driver.NativeInput{{Kind: "c", Path: "/native/b.c", Module: "app", Package: "app/b"}}},
		"a": {NativeInputs: []driver.NativeInput{{Kind: "link", Library: "m", Search: "/native/lib", Module: "app"}, {Kind: "asm", Path: "/boot.S"}}},
	})
	want := []string{"a: link -L/native/lib -lm from app (module-wide)", "a: asm …/boot.S from build.kg", "b: c …/native/b.c from app/b"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
	if len(nativeLines(nil)) != 0 {
		t.Fatal("empty report must omit native summary")
	}
}
