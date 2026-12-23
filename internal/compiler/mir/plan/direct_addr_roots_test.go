package plan_test

import (
	"testing"

	midir "kigumi/internal/compiler/mir/ir"
	"kigumi/internal/devkit/mirfixture"
)

func TestPlanAddrDoesNotBorrowACopyOfABoxedElement(t *testing.T) {
	p := mirfixture.Planned(t, `
type Pt = { pub mut x Int
 pub mut y Int }
type B = { pub mut s String
 pub mut g [Pt; 2] }
fn each(b: &mut B) { for r in &mut b.g { r.x = 5 } }
fn nested(a: &mut Array[[Pt; 2]]) { for r in a { for q in r { q.x = 1 } } }
fn main() -> Void! {}
`)
	for _, name := range []string{"main.each", "main.nested"} {
		f := mirfixture.FuncNamed(t, p, name)
		copied := map[midir.LocalID]bool{}
		for _, blk := range f.Blocks {
			for _, in := range blk.Insts {
				if in.Op == midir.OpUnboxDirect {
					copied[in.Dst] = true
				}
				if in.Op == midir.OpBorrow && f.IsAddr(in.Dst) && copied[in.Args[0]] {
					t.Errorf("%s borrows a copy of an element by address, so a write through it is lost:\n%s", name, p.Dump())
				}
			}
		}
	}
}

func TestPlanAddrHandsOnAMutReceiverWithoutBoxing(t *testing.T) {
	p := mirfixture.Planned(t, `
type W = { pub mut n Int }
fn W.setAll(mut self) { self.n = 7 }
fn W.sub(mut self) -> Int { self.setAll()
 5 }
fn main() -> Void! {}
`)
	f := mirfixture.FuncNamed(t, p, "main.W.sub")
	if n := mirfixture.CountOp(f, midir.OpBoxDirect); n != 0 {
		t.Errorf("handing self on boxes %d times:\n%s", n, p.Dump())
	}
}
