package driver

import (
	"strings"
	"testing"

	"kigumi/internal/base/platform"
	"kigumi/internal/interop/cheader"
	buildconfig "kigumi/internal/toolchain/config"
)

// The std file that defines c_long is picked by the same function every target goes through, and agrees with the C long the header importer assumes.
func TestPlatformFileLongMatchesImporterLayout(t *testing.T) {
	t.Parallel()
	triples := []string{
		"x86_64-linux-musl", "x86_64-linux-gnu", "aarch64-linux-musl", "riscv64-linux-musl", "x86-linux-musl", "arm-linux-musl",
		"x86_64-macos", "aarch64-macos", "x86_64-freebsd", "x86_64-netbsd", "x86_64-openbsd",
		"x86_64-windows-gnu", "x86_64-windows-msvc", "aarch64-windows-msvc", "x86-windows-gnu",
		"x86_64-uefi", "aarch64-uefi", "x86-uefi", "wasm32-wasi", "wasm32-freestanding",
		"x86_64-freestanding", "aarch64-freestanding", "riscv64-freestanding", "x86-freestanding",
		"aarch64-linux-android26", "x86_64-linux-android26", "aarch64-ios15.0", "x86_64-ios15.0-simulator",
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

// oracleCharUnsigned is plain char's signedness written from the ABI documents, independent of the target tables.
func oracleCharUnsigned(os, arch string) bool {
	if os == "windows" || os == "uefi" || os == "vita" || (os == "darwin" || os == "ios") && arch == "arm64" {
		return false
	}
	return arch == "arm64" || arch == "arm" || arch == "riscv64" || arch == "ppc"
}

// The c_char alias a target gets, the C model's plain char and the header importer's c_char each agree with the ABI documents, so a wrong entry in any one of them fails.
func TestPlatformFileCharMatchesImporterLayout(t *testing.T) {
	t.Parallel()
	for os := range platform.OS {
		for arch := range platform.Arch {
			want := oracleCharUnsigned(os, arch)
			wantType := map[bool]string{false: "i8", true: "u8"}[want]
			for _, sys := range []string{"", "none"} {
				m := &Module{target: buildconfig.Target{OS: os, Arch: arch, Sys: sys}}
				if got := m.target.Layout().C.CharUnsigned; got != want {
					t.Errorf("%s/%s: target layout says unsigned=%v, want %v", os, arch, got, want)
				}
				_, signed := m.platformFile("ctypes_charsigned.kg")
				_, unsigned := m.platformFile("ctypes_charunsigned.kg")
				if signed != !want || unsigned != want {
					t.Errorf("%s/%s sys=%q: charsigned=%v charunsigned=%v, want unsigned=%v", os, arch, sys, signed, unsigned, want)
				}
			}
			src, _ := cheader.Generate("pub extern fn f(a: c_char) c_char;\n", "", cheader.ABIFor(os, arch))
			if !strings.Contains(src, "pub fn f(a: "+wantType+") -> "+wantType) {
				t.Errorf("%s/%s: the importer maps c_char to something other than %s:\n%s", os, arch, wantType, src)
			}
		}
	}
}
