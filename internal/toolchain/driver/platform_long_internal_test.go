package driver

import (
	"testing"

	buildconfig "kigumi/internal/toolchain/config"
)

// The std file that defines c_long is picked by the same function every target goes through, and agrees with the C long the header importer assumes.
func TestPlatformFileLongMatchesImporterLayout(t *testing.T) {
	triples := []string{
		"x86_64-linux-musl", "x86_64-linux-gnu", "aarch64-linux-musl", "riscv64-linux-musl", "x86-linux-musl", "arm-linux-musl",
		"x86_64-macos", "aarch64-macos", "x86_64-freebsd", "x86_64-netbsd", "x86_64-openbsd",
		"x86_64-windows-gnu", "x86_64-windows-msvc", "aarch64-windows-msvc", "x86-windows-gnu",
		"x86_64-uefi", "aarch64-uefi", "x86-uefi", "wasm32-wasi", "wasm32-freestanding",
		"x86_64-freestanding", "aarch64-freestanding", "riscv64-freestanding", "x86-freestanding",
	}
	for _, triple := range triples {
		for _, sys := range []string{"", "none"} {
			target, err := buildconfig.ParseTarget(buildconfig.CompilerOptions{}, triple, sys)
			if err != nil {
				t.Fatalf("%s: %v", triple, err)
			}
			m := &Module{target: target}
			want := target.Layout().C.LongBits
			_, is32 := m.platformFile("ctypes_long32.kg")
			_, is64 := m.platformFile("ctypes_long64.kg")
			if is32 != (want == 32) || is64 != (want == 64) {
				t.Errorf("%s sys=%q: long32=%v long64=%v, importer assumes a %d-bit long", triple, sys, is32, is64, want)
			}
		}
	}
}
