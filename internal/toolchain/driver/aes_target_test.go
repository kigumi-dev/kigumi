package driver_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/driver"
)

const aesExport = `import aes from std/crypto/aes
import secret from std/secret

export(C) {
    pub fn blockLen() -> usize {
        let key = aes.Key.new(&secret.SecretBuffer.fromBytes(Bytes.zeros(16))).expect("key")
        key.encryptBlock(Bytes.zeros(16)).expect("block").len()
    }
}
`

func aesIR(t *testing.T, triple, sys string, sizeMin bool) string {
	t.Helper()
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "mod.kg"), []byte("Module {\n    name: \"aestarget\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n"), 0o644)
	os.WriteFile(filepath.Join(root, "main.kg"), []byte(aesExport), 0o644)
	target, err := buildconfig.ParseTarget(testCompiler(), triple, sys)
	if err != nil {
		t.Fatal(err)
	}
	std, _ := filepath.Abs("../../../std")
	m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std, Target: target, SizeMin: sizeMin})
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
func TestAesAsksTheCPUOnlyOnAHostedTarget(t *testing.T) {
	for _, tc := range []struct{ name, triple, sys string }{
		{"freestanding", "x86_64-freestanding", ""},
		{"uefi", "x86_64-uefi", ""},
		{"sys-none", "x86_64-linux-musl", "none"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ir := aesIR(t, tc.triple, tc.sys, false)
			if strings.Contains(ir, "cpuid") || strings.Contains(ir, "aesenc") {
				t.Fatalf("%s: the IR carries a cpuid or aesenc instruction", tc.name)
			}
		})
	}
	t.Run("hosted", func(t *testing.T) {
		t.Parallel()
		if ir := aesIR(t, "x86_64-linux-musl", "", false); !strings.Contains(ir, "cpuid") {
			t.Fatal("hosted x86_64 must reach the CPU check")
		}
	})
	t.Run("hosted-arm64", func(t *testing.T) {
		t.Parallel()
		ir := aesIR(t, "aarch64-linux-musl", "", false)
		if strings.Contains(ir, "cpuid") || strings.Contains(ir, "aesenc") {
			t.Fatal("an arm64 IR carries an x86 instruction")
		}
	})
}

func TestAesSelectsTheInstructionPathWhereTheCPUHasIt(t *testing.T) {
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
			want = strings.Contains(f, " aes ") && strings.Contains(f, " ssse3 ")
			break
		}
	}
	exe := buildProgram(t, "import aes from std/crypto/aes\n\nfn main() {\n    print \"${aes.hardwareAccelerated()}\"\n}\n")
	out, err := exec.Command(exe).Output()
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if got := strings.TrimSpace(string(out)); got != strconv.FormatBool(want) {
		t.Fatalf("hardwareAccelerated printed %q, /proc/cpuinfo says %v", got, want)
	}
}

// --size-min leaves the AES-NI kernels and the CPU check out; the default build keeps them.
func TestAesSizeMinDropsTheInstructionPath(t *testing.T) {
	t.Parallel()
	small := aesIR(t, "x86_64-linux-musl", "", true)
	if strings.Contains(small, "cpuid") || strings.Contains(small, "aesenc") {
		t.Fatal("a size-min IR carries a cpuid or aesenc instruction")
	}
	full := aesIR(t, "x86_64-linux-musl", "", false)
	if !strings.Contains(full, "cpuid") || !strings.Contains(full, "aesenc") || !strings.Contains(full, "aesdeclast") {
		t.Fatal("the default IR lost the instruction path")
	}
}

// The capability set is the same on every target: the asm kernels' buffer operands add no raw pointer, so erasing the key is the only one.
func TestAesCapabilitiesAreTheSameOnEveryTarget(t *testing.T) {
	t.Parallel()
	var sets [][]string
	for _, triple := range []string{"x86_64-linux-musl", "aarch64-linux-musl"} {
		root := t.TempDir()
		os.WriteFile(filepath.Join(root, "mod.kg"), []byte("Module {\n    name: \"caps\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n"), 0o644)
		os.WriteFile(filepath.Join(root, "main.kg"), []byte(aesExport), 0o644)
		target, err := buildconfig.ParseTarget(testCompiler(), triple, "")
		if err != nil {
			t.Fatal(err)
		}
		std, _ := filepath.Abs("../../../std")
		m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std, Target: target})
		if err != nil {
			t.Fatal(err)
		}
		a, err := driver.Analyze(m)
		if err != nil {
			t.Fatal(err)
		}
		if a.Prog == nil {
			t.Fatalf("%s: module has diagnostics", triple)
		}
		sets = append(sets, driver.Capabilities(a))
	}
	want := []string{"mem.secure-erase"}
	if !slices.Equal(sets[0], want) || !slices.Equal(sets[1], want) {
		t.Fatalf("capabilities: x86_64 %v, aarch64 %v; want %v on both", sets[0], sets[1], want)
	}
}
