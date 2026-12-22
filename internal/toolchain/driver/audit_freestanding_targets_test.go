package driver_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/driver"
)

func largeAggregateProgram(fields int) string {
	var decl, init []string
	for i := range fields {
		decl = append(decl, fmt.Sprintf("    pub f%d Int", i))
		init = append(init, fmt.Sprintf("f%d: %d", i, i))
	}
	return "type Big = {\n" + strings.Join(decl, "\n") + "\n}\n\n" +
		"fn id[T](x: T) -> T {\n    x\n}\n\n" +
		"fn pass[T](x: T) -> i32 {\n    let y = id(x)\n    1\n}\n\n" +
		"export(C) {\n    pub fn run() -> i32 {\n        let b = Big { " + strings.Join(init, ", ") + " }\n        pass(b)\n    }\n}\n"
}

const (
	minimalProgram = "export(C) {\n    pub fn answer() -> i32 {\n        7\n    }\n}\n"

	fixedArrayProgram = "fn id[T](x: T) -> T {\n    x\n}\n\n" +
		"fn pass[T](x: T) -> i32 {\n    let y = id(x)\n    1\n}\n\n" +
		"export(C) {\n    pub fn run() -> i32 {\n        let a = [3; 64]\n        pass(a)\n    }\n}\n"

	align16Program = "pub type Wide16 layout(C, align: 16) = {\n    pub tag u8\n}\n\n" +
		"export(C) {\n    pub fn align16(w: Wide16) -> u64 {\n        w.tag.toU64()\n    }\n}\n"

	nestedLayoutProgram = "import ffi from std/ffi\n\npub type Header layout(C) = {\n    pub magic u32\n    pub version u32\n}\n\n" +
		"pub type Table layout(C) = {\n    pub header Header\n    pub value u64\n}\n\n" +
		"export(C) {\n    pub fn probeNested(t: *const Table) -> u64 {\n        let table = unsafe { ffi.readRecord(t) }\n        table.value\n    }\n}\n"

	arithmeticProgram = "export(C) {\n    pub fn mix(a: Int, b: Int, f: Float) -> Float {\n" +
		"        (a / b + a % b).toFloat() * f\n    }\n\n" +
		"    pub fn wide(a: u64, b: u64) -> i32 {\n        let x: u128 = a.toU128()\n        let y: u128 = b.toU128()\n        let z = x * y + x / (y + 1)\n        if z > x { 1 } else { 0 }\n    }\n}\n"
)

var freestandingTargetPrograms = []struct{ name, src string }{
	{"minimal", minimalProgram},
	{"large record through generic", largeAggregateProgram(40)},
	{"fixed array through generic", fixedArrayProgram},
	{"wide arithmetic", arithmeticProgram},
	{"nested layout(C)", nestedLayoutProgram},
	{"align 16 by value", align16Program},
}

// Every freestanding target the table accepts, each as its own subtest so a regression names the target.
var freestandingTargets = []string{
	"x86_64-freestanding", "x86-freestanding", "arm-freestanding", "aarch64-freestanding", "riscv64-freestanding", "wasm32-freestanding",
	"x86_64-none", "x86-none", "arm-none", "aarch64-none", "riscv64-none", "wasm32-none",
	"x86_64-uefi", "x86-uefi", "arm-uefi", "aarch64-uefi", "riscv64-uefi",
	"aarch64-switch", "arm-3ds", "arm-vita", "mipsel-psp", "powerpc-wiiu",
}

// The backend lowers a large aggregate copy to memmove, and a 32-bit or wasm target calls compiler-rt helpers; the audit must accept both.
func TestBuildFreestandingTargetsPassAudit(t *testing.T) {
	requireZig(t)
	for _, triple := range freestandingTargets {
		for _, p := range freestandingTargetPrograms {
			t.Run(triple+"/"+p.name, func(t *testing.T) {
				t.Parallel()
				buildFreestandingProbe(t, triple, p.src)
			})
		}
	}
}

func TestParseTargetRejectsWasmUEFI(t *testing.T) {
	t.Parallel()
	if _, err := buildconfig.ParseTarget(testCompiler(), "wasm32-uefi", ""); err == nil || !strings.Contains(err.Error(), "wasm32 has no UEFI") {
		t.Fatalf("want a wasm32 UEFI rejection, got %v", err)
	}
}

// The audit reads wasm and 32-bit COFF objects too, so an undeclared libc call is named on them as it is on ELF.
func TestAuditRejectsDisallowedSymbolOnObjectFormats(t *testing.T) {
	requireZig(t)
	for _, triple := range []string{"wasm32-freestanding", "x86-uefi", "arm-freestanding"} {
		t.Run(triple, func(t *testing.T) {
			t.Parallel()
			root := writeAuditModule(t, "leaky", "extern int printf(const char *fmt, ...);\nint leak(void) { return printf(\"hi\\n\"); }\n")
			target, err := buildconfig.ParseTarget(testCompiler(), triple, "")
			if err != nil {
				t.Fatal(err)
			}
			std, _ := filepath.Abs("../../../std")
			m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std, Target: target})
			if err != nil {
				t.Fatal(err)
			}
			var buildErr bytes.Buffer
			ok, err := driver.BuildWith(m, filepath.Join(root, "leaky.a"), &buildErr, driver.BuildOptions{Target: target})
			if ok || err == nil || !strings.Contains(err.Error(), `"printf"`) {
				t.Fatalf("want an audit failure naming printf, got ok=%v err=%v", ok, err)
			}
		})
	}
}

func buildFreestandingProbe(t *testing.T, triple, src string) {
	t.Helper()
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "mod.kg"), []byte("Module {\n    name: \"audit\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n"), 0o644)
	os.WriteFile(filepath.Join(root, "main.kg"), []byte(src), 0o644)
	target, err := buildconfig.ParseTarget(testCompiler(), triple, "")
	if err != nil {
		t.Fatal(err)
	}
	std, _ := filepath.Abs("../../../std")
	m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std, Target: target})
	if err != nil {
		t.Fatal(err)
	}
	var buildErr bytes.Buffer
	if ok, err := driver.BuildWith(m, filepath.Join(root, "audit.a"), &buildErr, driver.BuildOptions{Target: target}); err != nil || !ok {
		t.Fatalf("build: %v\n%s", err, buildErr.String())
	}
}
