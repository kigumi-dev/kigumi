package plan_test

import (
	"testing"

	midir "kigumi/internal/compiler/mir/ir"
	"kigumi/internal/devkit/mirfixture"
)

func releasedLocals(f *midir.Func) map[midir.LocalID]int {
	out := map[midir.LocalID]int{}
	for _, blk := range f.Blocks {
		for _, in := range blk.Insts {
			if in.Op == midir.OpRelease {
				out[in.Args[0]]++
			}
		}
	}
	return out
}

func TestPlanReleasesATemporaryReadInTheBlockWhereBranchesJoin(t *testing.T) {
	t.Parallel()
	p := mirfixture.Planned(t, `
fn pick(v: Int) -> Bool {
    let n = (v.toUsize() || 0) + 1
    n > 3
}

fn main() -> Void! {}
`)
	f := mirfixture.FuncNamed(t, p, "main.pick")
	released := releasedLocals(f)
	for _, blk := range f.Blocks {
		for _, in := range blk.Insts {
			if in.Op == midir.OpAlias && f.Locals[in.Dst].Ent == 0 && f.Locals[in.Args[0]].Ent == 0 && released[in.Dst] != 1 {
				t.Errorf("the merged temporary %%%d is released %d times:\n%s", in.Dst, released[in.Dst], p.Dump())
			}
		}
	}
}

func TestPlanReleasesTheIndexOfASetIndexAfterIt(t *testing.T) {
	t.Parallel()
	p := mirfixture.Planned(t, `
fn put() {
    let mut a = [0; 3]
    a[1] = 5
}

fn main() -> Void! {}
`)
	f := mirfixture.FuncNamed(t, p, "main.put")
	released := releasedLocals(f)
	for _, blk := range f.Blocks {
		for _, in := range blk.Insts {
			if in.Op == midir.OpSetIndex && f.Locals[in.Args[1]].Ent == 0 && released[in.Args[1]] == 0 {
				t.Errorf("the index %%%d of the store is never released:\n%s", in.Args[1], p.Dump())
			}
		}
	}
}

func TestPlanReleasesBranchedTemporaryAtFullExpressionEnd(t *testing.T) {
	t.Parallel()
	p := mirfixture.Planned(t, `
type R = resource { pub n Int }
fn mk() -> R { R { n: 0 } }
fn rhs() -> Int { 0 }
fn main() -> Void! {
    let v = mk().n + if true { rhs() } else { rhs() }
    Ok(())
}
`)
	f := mirfixture.FuncNamed(t, p, "main.main")
	mkTemp, found := midir.LocalID(0), false
	binary := -1
	for b, blk := range f.Blocks {
		for _, in := range blk.Insts {
			if in.Op == midir.OpCall && in.Ent != 0 && p.R.Entity(in.Ent).Name == "mk" {
				mkTemp, found = in.Dst, true
			}
			if in.Op == midir.OpBinary && in.Str == "+" {
				binary = b
			}
		}
	}
	if !found || binary < 0 {
		t.Fatalf("main.main lacks the call or binary:\n%s", p.Dump())
	}
	released := releasedLocals(f)
	if released[mkTemp] != 1 {
		t.Fatalf("the branched resource temporary is released %d times:\n%s", released[mkTemp], p.Dump())
	}
	for b, blk := range f.Blocks {
		for _, in := range blk.Insts {
			if in.Op == midir.OpRelease && len(in.Args) == 1 && in.Args[0] == mkTemp && b != binary {
				t.Errorf("the branched resource temporary is released before the full expression ends:\n%s", p.Dump())
			}
		}
	}
}

func TestSpecializeDropsTheWitnessBindsOfAnInlinedDerivedEquals(t *testing.T) {
	t.Parallel()
	p := specialized(t, `
fn same(a: Int?, b: Int?) -> Bool { a == b }

fn fingerprint(a: Int?) -> u64 { hash(&a) }

fn main() -> Void! {}
`)
	same := mirfixture.FuncNamed(t, p, "main.same")
	if n := mirfixture.CountOp(same, midir.OpBind) + mirfixture.CountOp(same, midir.OpClosure) + mirfixture.CountOp(same, midir.OpFnItem); n != 0 {
		t.Errorf("main.same keeps %d witness values nothing receives:\n%s", n, p.Dump())
	}
	fingerprint := mirfixture.FuncNamed(t, p, "main.fingerprint")
	released := releasedLocals(fingerprint)
	for _, blk := range fingerprint.Blocks {
		for _, in := range blk.Insts {
			if in.Op == midir.OpBind && released[in.Dst] == 0 {
				t.Errorf("main.fingerprint binds %%%d and never releases it:\n%s", in.Dst, p.Dump())
			}
		}
	}
}
