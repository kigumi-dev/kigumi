package driver_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"kigumi/internal/lang/target"
	"kigumi/internal/toolchain/catalog"
	buildconfig "kigumi/internal/toolchain/config"
)

var consoleTriples = []string{"aarch64-switch", "arm-3ds", "arm-vita", "mipsel-psp", "powerpc-wiiu"}

func consoleImports(t *testing.T, bare bool) string {
	t.Helper()
	std, _ := filepath.Abs("../../../std")
	cat, err := catalog.LoadPolicy(std)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for i, e := range cat.Packages {
		inLayer := e.Layer == catalog.LayerFoundation || e.Layer == catalog.LayerAllocation
		if e.IsExp() || e.Path == "std/prelude" || !inLayer || e.Visibility != catalog.VisibilityPublic || e.HasSys(catalog.SysNone) != bare {
			continue
		}
		if _, err := os.Stat(filepath.Join(std, filepath.FromSlash(strings.TrimPrefix(e.Path, "std/")))); err != nil {
			continue
		}
		fmt.Fprintf(&b, "import p%d from %s\n", i, e.Path)
	}
	return b.String()
}

const consoleMain = "export(C) {\n    pub fn f() -> i32 {\n        1\n    }\n}\n"

// Every Foundation and Allocation package that builds without OS services checks on a console target.
func TestConsoleTargetChecksFoundationAndAllocation(t *testing.T) {
	imports := consoleImports(t, true)
	if imports == "" {
		t.Fatal("no Foundation or Allocation package found in the catalog")
	}
	for _, triple := range consoleTriples {
		t.Run(triple, func(t *testing.T) {
			t.Parallel()
			if out := checkOnTarget(t, triple, "", imports+consoleMain); strings.Contains(out, "error[") {
				t.Errorf("a no-OS package must check on %s:\n%s", triple, out)
			}
		})
	}
}

// A package that needs OS services is a diagnostic naming the target, never a crash.
func TestConsoleTargetReportsHostedOnlyPackages(t *testing.T) {
	imports := consoleImports(t, false)
	for _, triple := range consoleTriples {
		t.Run(triple, func(t *testing.T) {
			t.Parallel()
			src := "import proc from std/proc\n" + imports + consoleMain
			out := checkOnTarget(t, triple, "", src)
			if !strings.Contains(out, "E981") || strings.Contains(out, "--sys none") || !strings.Contains(out, "`std/proc` is not available on target "+triple) {
				t.Errorf("want an availability error for std/proc on %s:\n%s", triple, out)
			}
		})
	}
}

const scalarProbe = `
int sizes[] = {sizeof(long), sizeof(long double), _Alignof(long double), sizeof(void *), _Alignof(long long), _Alignof(double), (char)-1 < 0, sizeof(long long)};
`

// The layout facts agree with what zig cc reports for each console triple, with the device flags it is compiled with.
func TestConsoleLayoutMatchesCompiler(t *testing.T) {
	requireZig(t)
	cc := testCompiler().CCompiler()
	src := filepath.Join(t.TempDir(), "p.c")
	os.WriteFile(src, []byte(scalarProbe), 0o644)
	for _, triple := range consoleTriples {
		t.Run(triple, func(t *testing.T) {
			t.Parallel()
			tg, err := buildconfig.ParseTarget(testCompiler(), triple, "")
			if err != nil {
				t.Fatal(err)
			}
			out := filepath.Join(t.TempDir(), "p.ll")
			args := append(cc[1:len(cc):len(cc)], "-target", tg.CompileTripleFor(true))
			args = append(append(args, tg.DeviceFlags(true)...), "-S", "-emit-llvm", "-o", out, src)
			if b, err := exec.Command(cc[0], args...).CombinedOutput(); err != nil {
				t.Fatalf("%v\n%s", err, b)
			}
			ll, _ := os.ReadFile(out)
			m := regexp.MustCompile(`@sizes = .*\[(.*)\]`).FindSubmatch(ll)
			if m == nil {
				t.Fatalf("no sizes array in the IR:\n%s", ll)
			}
			var got []int
			for _, f := range regexp.MustCompile(`i32 (-?\d+)`).FindAllSubmatch(m[1], -1) {
				n, _ := strconv.Atoi(string(f[1]))
				got = append(got, n)
			}
			l := tg.Layout()
			want := []int{l.CSize(target.CLong), l.CSize(target.CLongDouble), l.CAlign(target.CLongDouble), l.CSize(target.CPointer), l.CAlign(target.CLongLong), l.CAlign(target.CDouble), b2i(!l.C.CharUnsigned), l.CSize(target.CLongLong)}
			if fmt.Sprint(got) != fmt.Sprint(want) {
				t.Errorf("compiler says %v, layout says %v (long, long double size, align, pointer, long long align, double align, signed char, long long size)", got, want)
			}
			assertLayoutAgrees(t, l, compilerDataLayout(t, cc, tg.CompileTripleFor(true), src))
		})
	}
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// Probes for the compiler-rt / libgcc helpers a console archive leaves for its SDK link:
// float and 64-bit conversions, 64-bit division and shifts, 128-bit arithmetic.
var consoleHelperProbes = []struct{ name, src string }{
	{"float to and from 64-bit integers", `export(C) {
    pub fn fromF64(x: f64) -> i64 { x.toInt() || 0 }
    pub fn fromF32(x: f32) -> i64 { x.toInt() || 0 }
    pub fn toF64s(x: i64) -> f64 { x.toFloat() }
    pub fn toF64u(x: u64) -> f64 { x.toFloat() }
    pub fn toF32s(x: i64) -> f32 { x.toF32() }
    pub fn toF32u(x: u64) -> f32 { x.toF32() }
    pub fn widen(x: f32) -> f64 { x.toF64() }
    pub fn narrow(x: f64) -> f32 { x.toF32() }
}
`},
	{"64-bit division, modulo and shifts", `export(C) {
    pub fn divs(a: i64, b: i64) -> i64 { a / b + a % b }
    pub fn divu(a: u64, b: u64) -> u64 { a / b + a % b }
    pub fn shifts(a: u64, n: usize) -> u64 { (a << n) ^ (a >> n) }
    pub fn shiftss(a: i64, n: usize) -> i64 { (a << n) ^ (a >> n) }
}
`},
	{"128-bit arithmetic and float conversion", `export(C) {
    pub fn wide(a: u64, b: u64) -> u64 {
        let x: u128 = a.toU128()
        let y: u128 = b.toU128()
        let z = x * y + x / (y + 1) + x % (y + 1) + (x << 7) + (y >> 3)
        let s: i128 = (x.toI128() || 0) * 3 / 5
        (z.toU64() || 0) + (s.toU64() || 0)
    }
    pub fn fromFloat(x: f64, y: f32) -> u64 {
        let a = x.toU128() || 0
        let b = y.toI128() || 0
        (a.toU64() || 0) + (b.toU64() || 0)
    }
    pub fn toFloat(a: u64) -> f64 {
        let x: i128 = (a.toU128().toI128() || 0) / 7
        x.toFloat() + a.toU128().toF32().toF64()
    }
}
`},
	{"float arithmetic and comparison", `export(C) {
    pub fn arith(a: f64, b: f64) -> f64 { a * b + a / b - a }
    pub fn arith32(a: f32, b: f32) -> f32 { a * b + a / b - a }
    pub fn cmp(a: f64, b: f64) -> i32 { if a < b { 1 } else if a == b { 2 } else if a >= b { 3 } else { 4 } }
    pub fn cmp32(a: f32, b: f32) -> i32 { if a <= b { 1 } else if a != b { 2 } else { 3 } }
}
`},
}

// Each console builds every probe through the audit, so the per-arch allowlist cannot drift from what the compilers emit.
func TestConsoleTargetsPassAuditOnHelperProbes(t *testing.T) {
	requireZig(t)
	for _, triple := range consoleTriples {
		for _, p := range consoleHelperProbes {
			t.Run(triple+"/"+p.name, func(t *testing.T) {
				t.Parallel()
				buildFreestandingProbe(t, triple, p.src)
			})
		}
	}
}
