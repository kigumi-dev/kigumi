// Package platform names the operating systems and architectures a file
// name can select with a suffix: main_linux.kg loads on Linux only,
// util_arm64.kg on arm64 only, x_linux_arm64.kg on both. `hosted` and
// `bare` are pseudo names for any OS and for no OS; `long32` and `long64`
// select by the width of C's `long`, `charsigned` and `charunsigned` by the
// signedness of plain `char`. A `_small` file loads in --size-min
// builds only and replaces the other files of its stem there.
package platform

import (
	"kigumi/internal/lang/target"
	"path/filepath"
	"runtime"
	"strings"
)

var OS = map[string]bool{
	"linux": true, "darwin": true, "android": true, "ios": true, "windows": true, "freebsd": true, "openbsd": true, "netbsd": true, "wasi": true,
	"freestanding": true, "uefi": true,
}

func init() {
	for _, os := range target.ConsoleOSes {
		OS[os] = true
	}
}

var Arch = map[string]bool{
	"amd64": true, "arm64": true, "riscv64": true, "wasm32": true, "386": true, "arm": true, "mipsle": true, "ppc": true,
}

// Bare reports a target without a std platform layer: no operating system, or a console SDK.
func Bare(os string) bool { return os == "freestanding" || os == "uefi" || target.Console(os) }

// LongBits is the width of C's `long`: 32 on Windows and UEFI (LLP64) and on
// every 32-bit architecture, 64 elsewhere.
func LongBits(os, arch string) int {
	switch {
	case os == "windows" || os == "uefi", arch == "386", arch == "arm", arch == "wasm32", arch == "mipsle", arch == "ppc":
		return 32
	}
	return 64
}

// Host is the running machine as a target.
func Host() (os, arch string) {
	arch = runtime.GOARCH
	if arch == "wasm" {
		arch = "wasm32"
	}
	return runtime.GOOS, arch
}

// File reports whether a file name carries a platform suffix and, if so,
// whether that suffix matches the target. The extension is ignored so the
// rule serves .kg, .c and .s alike.
func File(name, os, arch string) (tagged, matches bool) {
	base := strings.TrimSuffix(strings.TrimSuffix(name, filepath.Ext(name)), "_test")
	parts := strings.Split(base, "_")
	if len(parts) < 2 {
		return false, false
	}
	last := parts[len(parts)-1]
	switch {
	case Arch[last]:
		if len(parts) >= 3 && OS[parts[len(parts)-2]] {
			return true, parts[len(parts)-2] == os && last == arch
		}
		return true, last == arch
	case OS[last]:
		return true, last == os
	case last == "hosted":
		return true, !Bare(os)
	case last == "bare":
		return true, Bare(os)
	}
	if bits, ok := LongTag(name); ok {
		return true, LongBits(os, arch) == bits
	}
	if unsigned, ok := CharTag(name); ok {
		return true, CharUnsigned(os, arch) == unsigned
	}
	return false, false
}

// CharUnsigned reports plain `char` being unsigned on the target.
func CharUnsigned(os, arch string) bool { return target.ForArch(os, arch).C.CharUnsigned }

// CharTag reports the signedness a `charsigned` / `charunsigned` file name
// asks for, with the same caveat about the OS as LongTag.
func CharTag(name string) (unsigned, ok bool) {
	base := strings.TrimSuffix(strings.TrimSuffix(name, filepath.Ext(name)), "_test")
	switch {
	case strings.HasSuffix(base, "_charsigned"):
		return false, true
	case strings.HasSuffix(base, "_charunsigned"):
		return true, true
	}
	return false, false
}

// LongTag reports the width a `long32` / `long64` file name asks for. A caller that swaps the OS for freestanding must
// match these with the real OS, since the width follows the C ABI of the target.
func LongTag(name string) (bits int, ok bool) {
	base := strings.TrimSuffix(strings.TrimSuffix(name, filepath.Ext(name)), "_test")
	switch {
	case strings.HasSuffix(base, "_long32"):
		return 32, true
	case strings.HasSuffix(base, "_long64"):
		return 64, true
	}
	return 0, false
}

// Small reports a `_small` file, which only a --size-min build loads.
func Small(name string) bool {
	parts := strings.Split(strings.TrimSuffix(strings.TrimSuffix(name, filepath.Ext(name)), "_test"), "_")
	return len(parts) >= 2 && parts[len(parts)-1] == "small"
}

// Stem is the file name without its platform and profile suffixes (support_hosted.kg and support_small.kg share "support").
func Stem(name string) string {
	parts := strings.Split(strings.TrimSuffix(strings.TrimSuffix(name, filepath.Ext(name)), "_test"), "_")
	for len(parts) > 1 {
		last := parts[len(parts)-1]
		if !Arch[last] && !OS[last] && last != "hosted" && last != "bare" && last != "small" {
			break
		}
		parts = parts[:len(parts)-1]
	}
	return strings.Join(parts, "_")
}

// Parse reports a file's own OS/Arch tag without matching it against a
// target; os can also hold the literal pseudo-name "hosted" or "bare".
func Parse(name string) (os, arch string, tagged bool) {
	base := strings.TrimSuffix(strings.TrimSuffix(name, filepath.Ext(name)), "_test")
	parts := strings.Split(base, "_")
	if len(parts) < 2 {
		return "", "", false
	}
	last := parts[len(parts)-1]
	switch {
	case Arch[last]:
		if len(parts) >= 3 && OS[parts[len(parts)-2]] {
			return parts[len(parts)-2], last, true
		}
		return "", last, true
	case OS[last]:
		return last, "", true
	case last == "hosted", last == "bare", last == "long32", last == "long64", last == "charsigned", last == "charunsigned":
		return last, "", true
	}
	return "", "", false
}
