package driver_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/sys/cpu"

	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/driver"
)

// TestArchCpuidAndRdtsc runs the x86-64 inline-assembly primitives natively; rdrand must yield two
// distinct values where CPUID reports it and None elsewhere.
func TestArchCpuidAndRdtsc(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("std/arch's inline assembly is asserted for x86-64 Linux only")
	}
	src := `import arch from std/arch

fn draw() -> u64? {
    for _ in 0..10 {
        if arch.rdrand() is Some(v) {
            return Some(v)
        }
    }
    None
}

fn main() {
    let c = arch.cpuid(0, 0)
    print "cpuid=${c.ebx > 0} ${c.edx > 0} ${c.ecx > 0}"
    print "tsc=${arch.rdtsc() > 0}"
    arch.pause()
    let a = draw()
    let b = draw()
    print "rdrand=${a is Some(_)} ${a != b}"
}
`
	exe := buildProgram(t, src)
	out, err := exec.Command(exe).Output()
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	rdrand := "rdrand=false false\n"
	if cpu.X86.HasRDRAND {
		rdrand = "rdrand=true true\n"
	}
	if got, want := string(out), "cpuid=true true true\ntsc=true\n"+rdrand; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestArchHasShaNi(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("std/arch's inline assembly is asserted for x86-64 Linux only")
	}
	info, err := os.ReadFile("/proc/cpuinfo")
	if err != nil {
		t.Skipf("no /proc/cpuinfo: %v", err)
	}
	flags := map[string]bool{}
	for _, line := range strings.Split(string(info), "\n") {
		if rest, ok := strings.CutPrefix(line, "flags"); ok {
			for _, f := range strings.Fields(rest[strings.Index(rest, ":")+1:]) {
				flags[f] = true
			}
			break
		}
	}
	want := flags["sha_ni"] && flags["ssse3"] && flags["sse4_1"]
	exe := buildProgram(t, "import arch from std/arch\n\nfn main() {\n    print \"${arch.hasShaNi()}\"\n}\n")
	out, err := exec.Command(exe).Output()
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if got := strings.TrimSpace(string(out)); got != strconv.FormatBool(want) {
		t.Fatalf("hasShaNi printed %q, /proc/cpuinfo says %v", got, want)
	}
}

// TestArchPrivilegedPrimitivesCompile checks that the privileged asm bodies
// lower and link; they cannot be executed in user space.
func TestArchPrivilegedPrimitivesCompile(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("std/arch's privileged primitives are assembled for x86-64 Linux only")
	}
	src := `import arch from std/arch

fn usePrivileged() {
    unsafe {
        let _ = arch.rdmsr(0x10)
        arch.wrmsr(0x10, 0)
        arch.invlpg(0)
        let _ = arch.inb(0)
        arch.outb(0, 0)
        let _ = arch.rdrand()
        let _ = arch.readCr(3)
        arch.writeCr(3, 0)
    }
}

fn main() {
    if false {
        usePrivileged()
    }
}
`
	if exe := buildProgram(t, src); exe == "" {
		t.Fatal("privileged primitive build produced no executable")
	}
}

// TestArchAvailableOnFreestanding keeps std/arch importable on a target that
// has no OS, and under --sys none, since it depends only on inline assembly.
func TestArchAvailableOnFreestanding(t *testing.T) {
	t.Parallel()
	std, _ := filepath.Abs("../../../std")
	for _, tc := range []struct {
		name, target, sys string
	}{
		{"uefi", "x86_64-uefi", ""},
		{"sys-none", "x86_64-linux-musl", "none"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			os.WriteFile(filepath.Join(root, "mod.kg"), []byte("Module {\n    name: \"archgate\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n"), 0o644)
			os.WriteFile(filepath.Join(root, "main.kg"), []byte("import arch from std/arch\n\nfn main() {\n    arch.pause()\n}\n"), 0o644)
			target, err := buildconfig.ParseTarget(testCompiler(), tc.target, tc.sys)
			if err != nil {
				t.Fatal(err)
			}
			m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std, Target: target})
			if err != nil {
				t.Fatal(err)
			}
			res, err := driver.Check(m)
			if err != nil {
				t.Fatal(err)
			}
			if res.HasErrors() {
				t.Fatalf("std/arch should be available on %s:\n%s", tc.target, res.Render())
			}
		})
	}
}
