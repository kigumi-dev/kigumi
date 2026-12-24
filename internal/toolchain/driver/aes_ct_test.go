package driver_test

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/driver"
)

// aesCTSource reaches the whole public surface, so every function of the package is in the checked IR.
const aesCTSource = `import aes from std/crypto/aes
import secret from std/secret

fn main() {
    let raw = secret.SecretBuffer.fromBytes(Bytes.fill(7, 32))
    let key = aes.Key.software(&raw).expect("key")
    let fast = aes.Key.new(&raw).expect("key")
    let block = key.encryptBlock(Bytes.zeros(16)).expect("block")
    let back = fast.decryptBlock(block).expect("block")
    let stream = key.ctrCrypt(Bytes.zeros(16), Bytes.fill(1, 100)).expect("ctr")
    let mut buf = ByteBuffer.tryNew(64).expect("alloc")
    key.encryptBlocks(&mut buf, 0, 64).expect("ecb")
    fast.decryptBlocks(&mut buf, 16, 32).expect("ecb")
    let next = fast.ctrXor(Bytes.zeros(16), &mut buf, 0, 40).expect("ctr")
    let mut live = aes.Ctr.new(next).expect("counter")
    live.xor(&fast, &mut buf, 3, 50).expect("ctr")
    let more = live.crypt(&key, Bytes.fill(3, 21)).expect("ctr")
    let halves = secret.SecretBuffer.fromBytes(Bytes.fill(9, 32).concat(Bytes.fill(8, 32)))
    let xts = aes.Xts.software(&halves).expect("xts")
    let xfast = aes.Xts.new(&halves).expect("xts")
    let t = aes.Tweak.fromSector(3, aes.TweakOrder.Big)
    let sealed = xts.encryptBytes(Bytes.fill(2, 77), t).expect("xts")
    let opened = xfast.decryptBytes(sealed, aes.Tweak.fromBlock(Bytes.zeros(16)).expect("tweak")).expect("xts")
    xfast.encrypt(&mut buf, 0, 33, t).expect("xts")
    xfast.decrypt(&mut buf, 0, 33, t).expect("xts")
    _ = aes.Xts.fromKeys(aes.Key.new(&raw).expect("key"), aes.Key.software(&raw).expect("key"))
    print "${back.len()} ${stream.len()} ${opened.len()} ${more.len()} ${key.rounds()} ${fast.accelerated()} ${aes.hardwareAccelerated()}"
}
`

// aesStraightLine are the bit-plane functions whose machine code must hold no conditional branch.
var aesStraightLine = []string{
	"sbox", "invSbox", "invAffine", "shiftRow", "unshiftRow", "shiftRows", "invShiftRows", "xtime", "rowsDown",
	"mixColumns", "invMixColumns", "ortho", "spread", "unspread", "zip", "unzipLo", "toPlanes", "fromPlanes",
	"byteSwap", "subWord", "laneBits", "laneByte", "double", "xorWords",
}

var asmConditional = map[string]*regexp.Regexp{
	"x86_64-linux-musl":  regexp.MustCompile(`(?m)^\tj[a-z]+\b`),
	"aarch64-linux-musl": regexp.MustCompile(`(?m)^\t(?:b\.[a-z]+|cbn?z|tbn?z)\b`),
	"riscv64-linux-musl": regexp.MustCompile(`(?m)^\t(?:beq|bne|blt|bge|bltu|bgeu|beqz|bnez|bltz|bgez|blez|bgtz|bgt|ble|bgtu|bleu)\b`),
}

func stdDir() string {
	std, _ := filepath.Abs("../../../std")
	return std
}

func aesCTIR(t *testing.T, triple, std string) (string, string) {
	t.Helper()
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "mod.kg"), []byte("Module {\n    name: \"aesct\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n"), 0o644)
	os.WriteFile(filepath.Join(root, "main.kg"), []byte(aesCTSource), 0o644)
	target, err := buildconfig.ParseTarget(testCompiler(), triple, "")
	if err != nil {
		t.Fatal(err)
	}
	m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std, Entry: "main.kg", Target: target})
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	ir, ok, err := driver.Compile(m, &stderr)
	if err != nil || !ok {
		t.Fatalf("compile: %v\n%s", err, stderr.String())
	}
	return root, ir
}

// Hand-written asm kernels get inlined into their callers; they are not part of the compiled shape.
func withoutInlineAsm(body string) string {
	var kept []string
	inside := false
	for _, line := range strings.Split(body, "\n") {
		switch strings.TrimSpace(line) {
		case "#APP", "//APP":
			inside = true
		case "#NO_APP", "//NO_APP":
			inside = false
		default:
			if !inside {
				kept = append(kept, line)
			}
		}
	}
	return strings.Join(kept, "\n")
}

func conditionalBranch(triple, body string) string {
	for _, m := range asmConditional[triple].FindAllString(body, -1) {
		if m != "\tjmp" {
			return strings.TrimSpace(m)
		}
	}
	return ""
}

func aesAsmFunctions(asm string) map[string]string {
	marks := asmFunctionStart.FindAllStringSubmatchIndex(asm, -1)
	out := map[string]string{}
	for i, mark := range marks {
		name := strings.Trim(strings.TrimSpace(asm[mark[2]:mark[3]]), `"`)
		if !strings.HasPrefix(name, "std/crypto/aes.") {
			continue
		}
		end := len(asm)
		if i+1 < len(marks) {
			end = marks[i+1][0]
		}
		out[strings.TrimPrefix(name, "std/crypto/aes.")] = asm[mark[1]:end]
	}
	return out
}

// TestAesSoftwareCoreHasNoSecretShape checks the machine code of the shipped -O1 and -O2 builds only: -O0 keeps public checked-shift branches.
// No AES function divides or indexes memory by a register, and the bit-plane functions hold no conditional branch.
func TestAesSoftwareCoreHasNoSecretShape(t *testing.T) {
	t.Parallel()
	cc := ctCompiler()
	if len(cc) == 0 {
		t.Skip("neither clang nor zig is on PATH")
	}
	std, _ := filepath.Abs("../../../std")
	for triple := range asmConditional {
		t.Run(triple, func(t *testing.T) {
			t.Parallel()
			root, ir := aesCTIR(t, triple, std)
			irFuncs := parseIRFuncs(ir)
			irFile := filepath.Join(root, "main.ll")
			if err := os.WriteFile(irFile, []byte(ir), 0o644); err != nil {
				t.Fatal(err)
			}
			for _, level := range []string{"-O1", "-O2"} {
				asmFile := filepath.Join(root, strings.TrimPrefix(level, "-")+".s")
				if out, err := ctAssemble(cc, level, triple, irFile, asmFile); err != nil {
					t.Fatalf("%v: %v\n%s", cc, err, out)
				}
				data, err := os.ReadFile(asmFile)
				if err != nil {
					t.Fatal(err)
				}
				funcs := aesAsmFunctions(string(data))
				for _, name := range aesStraightLine {
					body, ok := funcs[name]
					if !ok {
						t.Errorf("%s %s: no function %s in the assembly", triple, level, name)
						continue
					}
					if ins := conditionalBranch(triple, body); ins != "" {
						t.Errorf("%s %s: %s holds the conditional branch %q:\n%s", triple, level, name, ins, body)
					}
				}
				for name, body := range funcs {
					if f := irFuncs[aesPrefix+name]; f != nil && f.asm {
						continue
					}
					if op := indexedMemoryOperand(triple, withoutInlineAsm(body)); op != "" {
						t.Errorf("%s %s: %s addresses memory through an index register: %q", triple, level, name, op)
					}
				}
				for name, body := range funcs {
					if ins := divisionInstruction(body, strings.Replace(triple, "musl", "gnu", 1)); ins != "" {
						t.Errorf("%s %s: %s holds %q", triple, level, name, ins)
					}
				}
			}
		})
	}
	// Negative control: the matchers must see a branch and a division.
	for triple, sample := range map[string]string{
		"x86_64-linux-musl":  "\ttestq %rdi, %rdi\n\tjne .L1\n",
		"aarch64-linux-musl": "\tcmp x0, #0\n\tb.ne .L1\n",
		"riscv64-linux-musl": "\tbnez a0, .L1\n",
	} {
		if conditionalBranch(triple, sample) == "" {
			t.Errorf("%s: the branch matcher missed %q", triple, sample)
		}
	}
	for triple, sample := range map[string]string{
		"x86_64-linux-musl":  "\tmovq 8(%rdi,%rax,8), %rcx\n",
		"aarch64-linux-musl": "\tldr x8, [x9, x10, lsl #3]\n",
		"riscv64-linux-musl": "\tadd a1, a1, a2\n\tld a0, 0(a1)\n",
	} {
		if indexedMemoryOperand(triple, sample) == "" {
			t.Errorf("%s: the addressing matcher missed %q", triple, sample)
		}
	}
	for triple, sample := range map[string]string{
		"x86_64-linux-musl":  "\tmovq 8(%rdi), %rcx\n\tmovq -16(%rbp), %rax\n\tleaq k(%rip), %rax\n",
		"aarch64-linux-musl": "\tldr x8, [x9, #8]\n\tldp x1, x2, [sp, #16]\n",
		"riscv64-linux-musl": "\taddi a1, a1, 8\n\tld a0, 8(a1)\n",
	} {
		if op := indexedMemoryOperand(triple, sample); op != "" {
			t.Errorf("%s: the addressing matcher flagged %q", triple, op)
		}
	}
	if op := indexedMemoryOperand("x86_64-linux-musl", withoutInlineAsm("\t#APP\n\tmovq 8(%rdi,%rax,8), %rcx\n\t#NO_APP\n")); op != "" {
		t.Errorf("an inline asm region was checked: %q", op)
	}
	if indexedMemoryOperand("x86_64-linux-musl", withoutInlineAsm("\t#APP\n\t#NO_APP\n\tmovq 8(%rdi,%rax,8), %rcx\n")) == "" {
		t.Error("code after an inline asm region was not checked")
	}
	if conditionalBranch("x86_64-linux-musl", "\tjmp .L1\n") != "" {
		t.Error("an unconditional jump counted as a branch")
	}
	if divisionInstruction("\tdivq %rcx\n", "x86_64-linux-gnu") == "" {
		t.Error("the division matcher missed divq")
	}
}
