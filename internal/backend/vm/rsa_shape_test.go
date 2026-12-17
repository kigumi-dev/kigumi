package vm

import (
	"io"
	"sort"
	"testing"

	"kigumi/internal/compiler/mir"
	mirbuild "kigumi/internal/compiler/mir/build"
	mirplan "kigumi/internal/compiler/mir/plan"
	"kigumi/internal/compiler/sem"
	"kigumi/internal/compiler/syntax"
	"kigumi/internal/devkit/semfixture"
	"kigumi/internal/lang/token"
	"kigumi/internal/toolchain/contract/schema"
)

// rsaShapeSources are two 768-bit CRT keys of the same width; each program decrypts a ciphertext chosen by
// its argument that fails the OAEP check, so the whole Montgomery, xgcd and Garner path runs with one verdict.
var rsaShapeSources = []string{
	`import hex from std/encoding/hex
import rsa from std/crypto/rsa
import secret from std/secret

fn sb(h: String) -> secret.SecretBuffer {
    secret.SecretBuffer.fromBytes(hex.decode(h).expect("hex"))
}

fn rnd(n: usize) -> Bytes! {
    Bytes.fill(0x5a, n)
}

fn shape(v: u64) -> u64 {
    let pk = rsa.fromRaw(hex.decode("bae94260e8dbbdb05db8d4d4e0b0884b2167e2aba1ed5fbaaea6d6fc41186b0cc6fcaff925a020a38ba7d16b762c46d7cab56b8036d2f55f1cbd514d63ee37cd67c559d1034433019f46555015ee6a2d17dff22c011f19809633bd0436335bb9").expect("n"), hex.decode("010001").expect("e")).expect("pk")
    let mut key = rsa.fromRawCrt(pk, sb("e0d7e1977feaf8470664e61575772b83f57d650f743c3e3ee30e5609d21294aadbaca06664e743e3103ca893de6c6caf"), sb("d4cfc4f910c4c329f39d4fca76589b1bfb8f07a0cc30ce5258a7fb51c9e70eab5b5bff17b8609a3ea327590acb39e817"), sb("327cc74f398e0d8a05498ad0aebbbfadb5e61e5746067103b6007619666e7dab9000475436bc2766493315b77e6e6249"), sb("74c0c44cecc1365d66b5109880131e8ddc965cd600106ab14cc8641e3c09d2c77a28dfabb0d0f6ee946e3af0ac0c49e3"), sb("5cb71ef857004c5a3d1057f8549bfe25629f59b64daba79e4afd06ba6cdee77d9952188cdb4b02b2bf981092b83e31f6"), rnd).expect("key")
    match rsa.decryptOaepSha256(&mut key, Bytes.zeros(0), Bytes.fill(v.truncate[u8](), 96)) {
        Ok(_) -> 1
        Err(_) -> 0
    }
}

fn main() {
    print "${shape(9)}"
}
`,
	`import hex from std/encoding/hex
import rsa from std/crypto/rsa
import secret from std/secret

fn sb(h: String) -> secret.SecretBuffer {
    secret.SecretBuffer.fromBytes(hex.decode(h).expect("hex"))
}

fn rnd(n: usize) -> Bytes! {
    Bytes.fill(0x5a, n)
}

fn shape(v: u64) -> u64 {
    let pk = rsa.fromRaw(hex.decode("bf1db8454ea2f496edff578721ce044c789a064f2f69717ae59ab493b7157a449d125f68046c4b079e7bd5374211dc0b8f17363ccea95c1677c73cf836b8ddad7ac4abd790bbfdc006fa005eb96102635a2bbb8fdc90866301de5752ab3d2f63").expect("n"), hex.decode("010001").expect("e")).expect("pk")
    let mut key = rsa.fromRawCrt(pk, sb("e677588f94c9e9890bcd1d87f6ae8a4422995bca4b2b52f3d4017dbf5d265f1fec41c9401c8e1d49033087dc776c3ac9"), sb("d44a4c03bf4ee6876b5c49fe2d404e7a7d7bb974815f47d5c8bf201a17bdead503888f37cb9f84427c0e85af25cd02cb"), sb("83d5475ab2e1216f1cca1397801bedc9f604c6061d23c64ae63e88211c76e3b94e1b7fb4e5e0c18dcf7e46696e030249"), sb("0b3bd341ef81b159412925113a3bc8eb5a708da3c8a4ce1c55ff2727ba51e677573486bfa11ad3d8e0cfb3eb4cc8c879"), sb("c898b45ed893a9fee15e8b5b322e37a5140fb8c56b137736cbce8753b910356eef5409bc4d5e226d00d85d7b0bd2fa8d"), rnd).expect("key")
    match rsa.decryptOaepSha256(&mut key, Bytes.zeros(0), Bytes.fill(v.truncate[u8](), 96)) {
        Ok(_) -> 1
        Err(_) -> 0
    }
}

fn main() {
    print "${shape(9)}"
}
`,
}

func buildRsaShapeProgram(t *testing.T, src string) *mir.Program {
	t.Helper()
	pkgs := map[string]*sem.Package{}
	for _, p := range semfixture.LoadStd(t, "../../../std") {
		pkgs[p.Path] = p
	}
	tree := syntax.Parse(token.NewFile("main/main.kg", []byte(src)))
	pkgs["main"] = &sem.Package{Path: "main", Files: []*syntax.Tree{tree}, Entry: tree}
	var paths []string
	for p := range pkgs {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	mod := &sem.Module{}
	for _, p := range paths {
		mod.Packages = append(mod.Packages, pkgs[p])
	}
	res := sem.CheckWith(mod, schema.GenerateDerive)
	if res.HasErrors() {
		t.Fatalf("check errors:\n%s", res.Render())
	}
	prog := mirbuild.Program(res)
	if prog.HasErrors() {
		t.Fatal("ownership errors")
	}
	if err := mirplan.Apply(prog, mirplan.Transform{Name: "plan-rc", Run: mirplan.RC}); err != nil {
		t.Fatalf("plan-rc: %v", err)
	}
	return prog
}

// TestRsaDecryptionHasFixedShape requires the same interpreter step count for two keys and two ciphertexts,
// so a key- or message-dependent branch or loop anywhere in the private-key path changes the count.
func TestRsaDecryptionHasFixedShape(t *testing.T) {
	t.Parallel()
	var want int64
	for ki, src := range rsaShapeSources {
		prog := buildRsaShapeProgram(t, src)
		for ai, v := range []int64{9, 10} {
			m, f, args, err := runFunction(prog, Options{Sandbox: true, StepLimit: int(^uint(0) >> 1), DepthLimit: 1 << 20}, "shape", []int64{v}, nil, io.Discard, io.Discard)
			if err != nil {
				t.Fatal(err)
			}
			if err := m.catch(func() { m.call(f, args) }); err != nil {
				t.Fatalf("key %d message %d: %v", ki, v, err)
			}
			steps := m.sh.steps.Load()
			if ki == 0 && ai == 0 {
				want = steps
				continue
			}
			if steps != want {
				t.Errorf("key %d message %d executed %d steps, key 0 message 9 executed %d: the work depends on the key or message", ki, v, steps, want)
			}
		}
	}
}
