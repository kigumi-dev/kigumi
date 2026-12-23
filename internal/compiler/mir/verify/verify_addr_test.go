package verify_test

import (
	"testing"

	midir "kigumi/internal/compiler/mir/ir"
	"kigumi/internal/devkit/mirfixture"
)

const addrRuleSrc = `
fn fill(a: &mut [Int; 4], v: Int) {
    a[0] = v
}

fn run() -> Int {
    let mut z: [Int; 4] = [0; 4]
    fill(&mut z, 5)
    z[0]
}

fn main() -> Void! {}
`

func TestVerifyAddrParameterNeedsItsSignature(t *testing.T) {
	p := mirfixture.Planned(t, addrRuleSrc)
	g := mirfixture.FuncNamed(t, p, "main.fill")
	g.DSig.Refs[0] = midir.ByValue
	mirfixture.WantRule(t, p, "direct", "of another type")
}

func TestVerifyAddrLocalIsDefinedOnce(t *testing.T) {
	p := mirfixture.Planned(t, addrRuleSrc)
	f := mirfixture.FuncNamed(t, p, "main.run")
	blk := &f.Blocks[0]
	for i, in := range blk.Insts {
		if in.Op == midir.OpBorrow {
			blk.Insts = append(blk.Insts[:i+1], append([]midir.Inst{in}, blk.Insts[i+1:]...)...)
			break
		}
	}
	mirfixture.WantRule(t, p, "addr", "defined once")
}
