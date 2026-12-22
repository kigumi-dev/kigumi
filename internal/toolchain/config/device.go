package config

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
)

// deviceSpec is everything a console triple needs beyond its name: the arch it implies, the LLVM triple for a plain clang,
// the CPU selection each compiler spells its own way (zig wants underscores and knows allegrex), and the flags both get.
type deviceSpec struct {
	zigArch     string
	arch        string
	clangTriple string
	zigCPU      []string
	clangCPU    []string
	flags       []string
}

// devices is the one table CompileTripleFor and DeviceFlags read. No -fPIC for the Switch: the archive build always adds -fPIE, which wins.
// -mtp=soft is aarch64-rejected by zig and -mword-relocations unknown to it, so only the 3DS row keeps -mtp=soft.
var devices = map[string]deviceSpec{
	"switch": {"aarch64", "arm64", "aarch64-none-elf",
		[]string{"-mcpu=cortex_a57+crc+crypto"}, []string{"-mcpu=cortex-a57+crc+crypto"},
		[]string{"-ftls-model=local-exec", "-D__SWITCH__"}},
	"3ds": {"arm", "arm", "armv6k-none-eabihf",
		[]string{"-march=armv6k", "-mtune=mpcore"}, []string{"-march=armv6k", "-mtune=mpcore"},
		[]string{"-mfloat-abi=hard", "-mtp=soft", "-D__3DS__"}},
	"vita": {"arm", "arm", "armv7a-none-eabihf",
		[]string{"-mcpu=cortex_a9", "-mfpu=neon"}, []string{"-mcpu=cortex-a9", "-mfpu=neon"},
		[]string{"-mfloat-abi=hard", "-fsigned-char", "-D__vita__"}},
	"psp": {"mipsel", "mipsle", "mipsel-none-elf",
		[]string{"-mcpu=allegrex"}, []string{"-mcpu=mips2", "-msingle-float"},
		[]string{"-G0", "-D__PSP__", "-DPSP"}},
	"wiiu": {"powerpc", "ppc", "powerpc-none-eabi",
		[]string{"-mcpu=750"}, []string{"-mcpu=750"},
		[]string{"-mhard-float", "-DESPRESSO", "-D__WIIU__", "-D__WUT__"}},
}

// Device reports a console target: it builds as an archive for the SDK's own link and has no std platform layer yet.
func (t Target) Device() bool { _, ok := devices[t.OS]; return ok }

// DeviceFlags are the C compiler flags the device needs on top of the triple; nil for any other target.
func (t Target) DeviceFlags(zig bool) []string {
	d, ok := devices[t.OS]
	if !ok {
		return nil
	}
	cpu := d.clangCPU
	if zig {
		cpu = d.zigCPU
	}
	return slices.Concat(cpu, d.flags)
}

// DeviceDigest hashes the device's whole table row, both compilers' spellings, so editing the table changes the fingerprint.
func (t Target) DeviceDigest() string {
	d := devices[t.OS]
	h := sha256.New()
	for _, part := range [][]string{{d.clangTriple}, d.zigCPU, d.clangCPU, d.flags} {
		fmt.Fprintf(h, "%q;", part)
	}
	return hex.EncodeToString(h.Sum(nil))[:12]
}

// PositionIndependent reports whether the archive's objects are built -fPIC/-fPIE; wasm32 would import its memory base, and
// the PSP links a static executable (zig 0.17 also leaves its runtime's local symbols unresolved when mips is built PIC).
func (t Target) PositionIndependent() bool { return t.Arch != "wasm32" && t.OS != "psp" }

// CompileTripleFor is the triple handed to the C compiler: zig's console OS names only mean something to zig,
// so a plain clang gets the LLVM triple from the same table.
func (t Target) CompileTripleFor(zig bool) string {
	if d, ok := devices[t.OS]; ok && !zig {
		return d.clangTriple
	}
	return t.CompileTriple()
}
