package plan_test

import (
	"testing"

	midir "kigumi/internal/compiler/mir/ir"
	"kigumi/internal/devkit/mirfixture"
)

const staleSrc = `
type R = { mut a Int, b Int }

fn two(a: [Int; 3], b: [Int; 3], k: Int) -> Int { a[0] * 1000 + b[0] * 10 + k }
fn rec(a: R, k: Int) -> Int { a.a * 10 + k }

fn written() -> Int {
    let mut z = [1; 3]
    two(z, { z[0] = 2; z }, { z[0] = 3; 1 })
}

fn writtenRecord() -> Int {
    let mut r = R { a: 1, b: 0 }
    rec(r, { r.a = 2; 0 })
}

type Inner = { mut s String, n Int }
type Outer = { mut i Inner, k Int }

fn inner(a: Inner, k: Int) -> Int { a.n + k }

fn projected() -> Int {
    let mut o = Outer { i: Inner { s: "a", n: 1 }, k: 0 }
    inner(o.i, { o.i.s = "b"; 0 })
}

fn quiet() -> Int {
    let z = [1; 3]
    two(z, z, 1)
}

fn main() -> Void! {}
`

func copiesBeforeWrites(f *midir.Func) (before, between int) {
	writes := 0
	for _, blk := range f.Blocks {
		for _, in := range blk.Insts {
			switch {
			case in.Op == midir.OpSetIndex || in.Op == midir.OpSetField:
				writes++
			case in.Op == midir.OpShare && in.Copy && writes == 0:
				before++
			case in.Op == midir.OpShare && in.Copy && writes == 1:
				between++
			}
		}
	}
	return
}

func TestPlanCopiesAnArgumentBeforeALaterOneWritesIt(t *testing.T) {
	t.Parallel()
	p := mirfixture.Planned(t, staleSrc)
	if before, between := copiesBeforeWrites(mirfixture.FuncNamed(t, p, "main.written")); before != 1 || between != 1 {
		t.Errorf("written copies %d before the first write and %d between the writes, want 1 and 1:\n%s", before, between, p.Dump())
	}
	if before, _ := copiesBeforeWrites(mirfixture.FuncNamed(t, p, "main.writtenRecord")); before != 1 {
		t.Errorf("writtenRecord copies %d times before the write, want 1:\n%s", before, p.Dump())
	}
	if before, _ := copiesBeforeWrites(mirfixture.FuncNamed(t, p, "main.projected")); before != 1 {
		t.Errorf("projected copies %d times before the write, want 1:\n%s", before, p.Dump())
	}
}

func TestPlanLeavesAnArgumentNoWriteReachesToTheCall(t *testing.T) {
	t.Parallel()
	p := mirfixture.Planned(t, staleSrc)
	f := mirfixture.FuncNamed(t, p, "main.quiet")
	for _, blk := range f.Blocks {
		for k, in := range blk.Insts {
			if in.Op != midir.OpShare {
				continue
			}
			if next := blk.Insts[k+1]; next.Op != midir.OpShare && next.Op != midir.OpCall {
				t.Errorf("quiet copies away from the call (next %v):\n%s", next.Op, p.Dump())
			}
		}
	}
}

func TestPlanReleasesTheProjectionItCopiedEarly(t *testing.T) {
	t.Parallel()
	p := mirfixture.Planned(t, staleSrc)
	f := mirfixture.FuncNamed(t, p, "main.projected")
	for _, blk := range f.Blocks {
		for k, in := range blk.Insts {
			if in.Op != midir.OpShare || !in.Copy {
				continue
			}
			if next := blk.Insts[k+1]; next.Op != midir.OpRelease || next.Args[0] != in.Args[0] {
				t.Errorf("the projection %%%d is not released after its copy:\n%s", in.Args[0], p.Dump())
			}
			return
		}
	}
	t.Errorf("projected makes no copy:\n%s", p.Dump())
}
