package driver_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/toolchain/driver"
)

// rsaCTSource drives the private-key path so the runtime-width kernel is
// lowered; it is only compiled, never run.
const rsaCTSource = `import hex from std/encoding/hex
import rsa from std/crypto/rsa
import secret from std/secret

fn sb(h: String) -> secret.SecretBuffer {
    secret.SecretBuffer.fromBytes(hex.decode(h).expect("hex"))
}

fn rnd(n: usize) -> Bytes! {
    Bytes.fill(0x5a, n)
}

fn main() {
    let arg = host.args().get(1) || "1"
    let v = (arg.toBytes().get(0) || 48).wrappingSub(40)
    let pk = rsa.fromRaw(hex.decode("bae94260e8dbbdb05db8d4d4e0b0884b2167e2aba1ed5fbaaea6d6fc41186b0cc6fcaff925a020a38ba7d16b762c46d7cab56b8036d2f55f1cbd514d63ee37cd67c559d1034433019f46555015ee6a2d17dff22c011f19809633bd0436335bb9").expect("n"), hex.decode("010001").expect("e")).expect("pk")
    let mut key = rsa.fromRawCrt(pk, sb("e0d7e1977feaf8470664e61575772b83f57d650f743c3e3ee30e5609d21294aadbaca06664e743e3103ca893de6c6caf"), sb("d4cfc4f910c4c329f39d4fca76589b1bfb8f07a0cc30ce5258a7fb51c9e70eab5b5bff17b8609a3ea327590acb39e817"), sb("327cc74f398e0d8a05498ad0aebbbfadb5e61e5746067103b6007619666e7dab9000475436bc2766493315b77e6e6249"), sb("74c0c44cecc1365d66b5109880131e8ddc965cd600106ab14cc8641e3c09d2c77a28dfabb0d0f6ee946e3af0ac0c49e3"), sb("5cb71ef857004c5a3d1057f8549bfe25629f59b64daba79e4afd06ba6cdee77d9952188cdb4b02b2bf981092b83e31f6"), rnd).expect("key")
    let verdict = match rsa.decryptOaepSha256(&mut key, Bytes.zeros(0), Bytes.fill(v, 96)) {
        Ok(_) -> "ok"
        Err(e) -> e.message()
    }
    print verdict
}
`

// rsaKernelFunction names the kernel and its helpers, whatever length instance they are, which must contain no
// division: every divisor in them would be a secret-width value.
func rsaKernelFunction(name string) bool {
	name, _, _ = strings.Cut(name, "[")
	const rsa = "std/crypto/rsa."
	if strings.HasPrefix(name, "std/crypto/bigint.") {
		return true
	}
	if !strings.Contains(name, rsa) {
		for _, f := range []string{"len", "get", "set", "zero", "copy", "buffer", "bufferMut"} {
			if name == "std/secret.SecretLimbs."+f {
				return true
			}
		}
		return false
	}
	rest := name[strings.Index(name, rsa)+len(rsa):]
	if strings.HasPrefix(rest, "Mont.") {
		return true
	}
	for _, f := range []string{"addModulo", "addRaw", "subRaw", "ltSecret", "shiftRight1", "isOneMask", "equalMask", "resizeLimbs", "rsadpCrt", "rsadpExponent", "halfPower", "eqMask64"} {
		if rest == f {
			return true
		}
	}
	return false
}

// TestRsaKernelsHaveNoDivision checks the IR and machine code of the private-key path on three targets at
// O1 and O2 for division or remainder instructions, whose latency depends on the operands.
func TestRsaKernelsHaveNoDivision(t *testing.T) {
	t.Parallel()
	cc := ctCompiler()
	if len(cc) == 0 {
		t.Skip("neither clang nor zig is on PATH")
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "mod.kg"), []byte("Module {\n    name: \"rsact\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "main.kg"), []byte(rsaCTSource), 0o644); err != nil {
		t.Fatal(err)
	}
	std, _ := filepath.Abs("../../../std")
	m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std, Entry: "main.kg"})
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	ir, ok, err := driver.Compile(m, &stderr)
	if err != nil || !ok {
		t.Fatalf("compile: %v\n%s", err, stderr.String())
	}
	definedBodies := map[string]string{}
	for _, mt := range irDefine.FindAllStringSubmatch(ir, -1) {
		if !rsaKernelFunction(mt[1]) {
			continue
		}
		definedBodies[mt[1]] = mt[2]
		if irDivision.MatchString(mt[2]) {
			t.Errorf("%s contains a division or remainder in IR:\n%s", mt[1], mt[2])
		}
	}
	for _, want := range []string{"std/crypto/rsa.Mont.mul", "std/crypto/rsa.Mont.inverse", "std/crypto/rsa.Mont.powSecret", "std/crypto/rsa.rsadpCrt", "std/crypto/rsa.Mont.reduceWide", "std/crypto/bigint.montMul", "std/crypto/bigint.inverseLimbs"} {
		if len(irInstances(definedBodies, want)) == 0 {
			t.Fatalf("generated IR defines no instance of %s", want)
		}
	}
	if t.Failed() {
		return
	}
	irFile := filepath.Join(root, "main.ll")
	if err := os.WriteFile(irFile, []byte(ir), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, triple := range []string{"x86_64-linux-gnu", "aarch64-linux-gnu", "riscv64-linux-gnu"} {
		for _, level := range []string{"-O1", "-O2"} {
			t.Run(triple+"/"+level, func(t *testing.T) {
				asm := filepath.Join(root, triple+level+".s")
				if out, err := ctAssemble(cc, level, triple, irFile, asm); err != nil {
					t.Fatalf("%v: %v\n%s", cc, err, out)
				}
				data, err := os.ReadFile(asm)
				if err != nil {
					t.Fatal(err)
				}
				marks := asmFunctionStart.FindAllStringSubmatchIndex(string(data), -1)
				seen := 0
				for i, mark := range marks {
					name := strings.TrimSpace(string(data)[mark[2]:mark[3]])
					if !rsaKernelFunction(name) {
						continue
					}
					seen++
					end := len(data)
					if i+1 < len(marks) {
						end = marks[i+1][0]
					}
					body := string(data)[mark[1]:end]
					if ins := divisionInstruction(body, triple); ins != "" {
						t.Errorf("%s contains %q on %s %s:\n%s", name, ins, triple, level, body)
					}
				}
				if seen == 0 {
					t.Fatal("no rsa kernel functions in assembly")
				}
			})
		}
	}
}
