package driver_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// aesEdit changes one file of the copied std tree: old is replaced by new, and an empty old appends new to the file.
type aesEdit struct{ file, old, new string }

func aesCopyStd(t *testing.T, dir string, edits []aesEdit) {
	t.Helper()
	std, _ := filepath.Abs("../../../std")
	byFile := map[string][]aesEdit{}
	for _, e := range edits {
		byFile[e.file] = append(byFile[e.file], e)
	}
	err := filepath.Walk(std, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(std, p)
		dst := filepath.Join(dir, rel)
		if info.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		for _, e := range byFile[filepath.ToSlash(rel)] {
			switch {
			case e.old == "":
				data = append(data, e.new...)
			case !strings.Contains(string(data), e.old):
				t.Fatalf("edit target %q not found in %s", e.old, rel)
			default:
				data = []byte(strings.Replace(string(data), e.old, e.new, 1))
			}
		}
		return os.WriteFile(dst, data, info.Mode())
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestAesNoSecretReachesAnIndexOrBranch analyses the whole emitted IR, every public entry point included, on each architecture.
func TestAesNoSecretReachesAnIndexOrBranch(t *testing.T) {
	t.Parallel()
	for _, triple := range []string{"x86_64-linux-musl", "aarch64-linux-musl", "riscv64-linux-musl"} {
		t.Run(triple, func(t *testing.T) {
			t.Parallel()
			_, ir := aesCTIR(t, triple, stdDir())
			funcs := parseIRFuncs(ir)
			checked := 0
			for n, f := range funcs {
				if strings.HasPrefix(n, aesPrefix) && !f.asm {
					checked++
				}
			}
			for _, want := range []string{"Ctr.xor", "Ctr.wholeBlocks", "Key.build", "Xts.build", "Key.encryptBlocks", "Key.ctrXor", "Xts.steal", "expandKey", "hwKeys", "addKey"} {
				if funcs[aesPrefix+want] == nil {
					t.Errorf("%s is not in the checked IR", want)
				}
			}
			if checked < 60 {
				t.Fatalf("only %d aes functions checked", checked)
			}
			for _, use := range aesSecretFlows(ir) {
				t.Errorf("a secret reaches a sink: %s", use)
			}
		})
	}
}

const (
	addKeyAt  = "    let at = round * 8\n"
	leakSink  = "\npub pure fn leakSink(b: &ByteBuffer, x: u64) {\n    _ = b.getU64(x.toUsize())\n}\n"
	leakBr    = "\npub pure fn leakBranch(x: u64) {\n    if x == 3 {\n        panic(\"x\")\n    }\n}\n"
	junkBuf   = "    let mut junk = ByteBuffer.tryNew(16) || panic(\"x\")\n"
	softHead  = "// The bitsliced block core: four blocks per call, round keys already in plane form.\n"
	memImport = "import mem from std/mem\n\n"
)

func addKeyEdit(newText string) aesEdit { return aesEdit{"crypto/aes/soft.kg", addKeyAt, newText} }

// TestAesSecretFlowCheckSeesLeaks plants each leak in a copy of the std tree and requires the analysis to report it.
func TestAesSecretFlowCheckSeesLeaks(t *testing.T) {
	t.Parallel()
	soft := "crypto/aes/soft.kg"
	mutations := map[string][]aesEdit{
		"helper-indexed": {
			{soft, "        q0: p.q0 ^ rk.getU64(at)\n", "        q0: p.q0 ^ peek(rk, at, p.q1)\n"},
			{soft, "", "\npure fn peek(rk: &ByteBuffer, at: usize, s: u64) -> u64 {\n    rk.getU64(at + (s & 1).toUsize())\n}\n"},
		},
		"returned-index": {addKeyEdit(addKeyAt[:len(addKeyAt)-1] + " + lowBit(p)\n"), {soft, "", "\npure fn lowBit(p: Planes) -> usize {\n    (p.q0 & 1).toUsize()\n}\n"}},
		"word-branch": {
			{"crypto/aes/schedule.kg", "    rk\n}", "    if (wordAt(&rk, 0) & 1) == 1 {\n        rk.setU64(0, 0)\n    }\n    rk\n}"},
		},
		"ctr-leak": {
			{"crypto/aes/ctr.kg", "    if at % 16 == 0 {", "    if (buf.getU64(at / 8) & 1) == 1 {\n        self.used = 0\n    }\n    if at % 16 == 0 {"},
		},
		"hw-named-helper": {addKeyEdit(addKeyAt[:len(addKeyAt)-1] + " + hwLeak(p, rk)\n"), {soft, "", "\npure fn hwLeak(p: Planes, rk: &ByteBuffer) -> usize {\n    rk.getU64((p.q0 & 1).toUsize()).toUsize()\n}\n"}},
		"byte-source":     {addKeyEdit(addKeyAt[:len(addKeyAt)-1] + " + rk.get(0).expect(\"x\").toUsize()\n")},
		"byte-sink":       {addKeyEdit(addKeyAt + "    _ = rk.get((p.q0 & 7).toUsize())\n")},
		"record-copy": {
			addKeyEdit("    let held = Hold { v: p.q0 & 1 }\n    let at = round * 8 + held.v.toUsize()\n"),
			{soft, "", "\ntype Hold = {\n    v u64\n}\n"},
		},
		"other-package-sink": {
			{soft, softHead, memImport + softHead}, addKeyEdit(addKeyAt + "    mem.leakSink(rk, p.q0)\n"), {"mem/mem.kg", "", leakSink},
		},
		"other-package-branch": {
			{soft, softHead, memImport + softHead}, addKeyEdit(addKeyAt + "    mem.leakBranch(p.q0)\n"), {"mem/mem.kg", "", leakBr},
		},
		"set-index":   {addKeyEdit(addKeyAt + junkBuf + "    junk.set((p.q0 & 7).toUsize(), 1)\n")},
		"slice-bound": {addKeyEdit(addKeyAt + "    _ = Bytes.fill(1, 16).slice((p.q0 & 7).toUsize(), 9)\n")},
		"copy-length": {addKeyEdit(addKeyAt + junkBuf + "    junk.copyFrom(0, Bytes.zeros(16), 0, (p.q0 & 7).toUsize())\n")},
		"alloc-size":  {addKeyEdit(addKeyAt + "    _ = ByteBuffer.tryNew((p.q0 & 7).toUsize())\n")},
		"out-parameter": {
			addKeyEdit("    let mut o = Out { v: 0 }\n    setOut(&mut o, p)\n    let at = round * 8 + o.v.toUsize()\n"),
			{soft, "", "\ntype Out = {\n    mut v u64\n}\n\npure fn setOut(o: &mut Out, p: Planes) {\n    o.v = p.q0 & 1\n}\n"},
		},
		"self-field-out-parameter": {
			{"crypto/aes/ctr.kg", "    mem.secureErase(&mut scratch)\n    self.lo = next.lo", "    mem.secureErase(&mut scratch)\n    self.used = (buf.getU64(at / 8) & 1).toUsize()\n    self.lo = next.lo"},
		},
		"closure-index":  {addKeyEdit(addKeyAt + "    let f = (x: u64) => {\n        let t = ByteBuffer.tryNew(64) || panic(\"x\")\n        t.getU64((x & 7).toUsize())\n    }\n    _ = f(p.q0)\n")},
		"closure-branch": {addKeyEdit(addKeyAt + "    let f = (x: u64) => {\n        if x == 3 {\n            1\n        } else {\n            2\n        }\n    }\n    _ = f(p.q0)\n")},
		"fn-value": {
			addKeyEdit(addKeyAt + "    let f = branchy\n    _ = f(p.q0)\n"),
			{soft, "", "\npure fn branchy(x: u64) -> u64 {\n    if x == 3 {\n        1\n    } else {\n        2\n    }\n}\n"},
		},
	}
	for name, edits := range mutations {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			aesCopyStd(t, dir, edits)
			_, ir := aesCTIR(t, "x86_64-linux-musl", dir)
			if len(aesSecretFlows(ir)) == 0 {
				t.Fatalf("the leak %s went unseen", name)
			}
		})
	}
}
