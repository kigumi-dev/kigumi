package driver_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/driver"
)

const sha256Export = "import sha256 from std/crypto/sha256\n\nexport(C) {\n    pub fn digestLen() -> usize {\n        sha256.sum(b\"abc\").len()\n    }\n}\n"

func sha256IR(t *testing.T, triple, sys string, sizeMin ...bool) string {
	t.Helper()
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "mod.kg"), []byte("Module {\n    name: \"shatarget\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n"), 0o644)
	os.WriteFile(filepath.Join(root, "main.kg"), []byte(sha256Export), 0o644)
	target, err := buildconfig.ParseTarget(testCompiler(), triple, sys)
	if err != nil {
		t.Fatal(err)
	}
	std, _ := filepath.Abs("../../../std")
	m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std, Target: target, SizeMin: len(sizeMin) > 0 && sizeMin[0]})
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	ir, ok, err := driver.Compile(m, &stderr)
	if err != nil || !ok {
		t.Fatalf("%s %s: no IR: %v %s", triple, sys, err, stderr.String())
	}
	return ir
}

// CPUID faults in an SGX enclave and traps in TDX / SEV guests.
func TestSha256AsksTheCPUOnlyOnAHostedTarget(t *testing.T) {
	for _, tc := range []struct{ name, triple, sys string }{
		{"freestanding", "x86_64-freestanding", ""},
		{"uefi", "x86_64-uefi", ""},
		{"sys-none", "x86_64-linux-musl", "none"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ir := sha256IR(t, tc.triple, tc.sys)
			if strings.Contains(ir, "cpuid") || strings.Contains(ir, "sha256rnds2") {
				t.Fatalf("%s: the IR carries a cpuid or sha256rnds2 instruction", tc.name)
			}
		})
	}
	t.Run("hosted", func(t *testing.T) {
		t.Parallel()
		if ir := sha256IR(t, "x86_64-linux-musl", ""); !strings.Contains(ir, "cpuid") {
			t.Fatal("hosted x86_64 must reach the CPU check")
		}
	})
}

func TestSha256SelectsTheInstructionPathWhereTheCPUHasIt(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("the instruction path is x86-64 Linux here")
	}
	info, err := os.ReadFile("/proc/cpuinfo")
	if err != nil {
		t.Skipf("no /proc/cpuinfo: %v", err)
	}
	want := false
	for _, line := range strings.Split(string(info), "\n") {
		if strings.HasPrefix(line, "flags") {
			f := " " + line + " "
			want = strings.Contains(f, " sha_ni ") && strings.Contains(f, " ssse3 ") && strings.Contains(f, " sse4_1 ")
			break
		}
	}
	exe := buildProgram(t, "import sha256 from std/crypto/sha256\n\nfn main() {\n    print \"${sha256.hardwareAccelerated()}\"\n}\n")
	out, err := exec.Command(exe).Output()
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if got := strings.TrimSpace(string(out)); got != strconv.FormatBool(want) {
		t.Fatalf("hardwareAccelerated printed %q, /proc/cpuinfo says %v", got, want)
	}
}

// --size-min leaves the SHA-NI kernel and the CPU check out; the default build keeps them.
func TestSha256SizeMinDropsTheInstructionPath(t *testing.T) {
	t.Parallel()
	small := sha256IR(t, "x86_64-linux-musl", "", true)
	if strings.Contains(small, "cpuid") || strings.Contains(small, "sha256rnds2") {
		t.Fatal("a size-min IR carries a cpuid or sha256rnds2 instruction")
	}
	full := sha256IR(t, "x86_64-linux-musl", "")
	if !strings.Contains(full, "cpuid") || !strings.Contains(full, "sha256rnds2") {
		t.Fatal("the default IR lost the instruction path")
	}
}
