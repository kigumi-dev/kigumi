package plan_test

import (
	"testing"

	midir "kigumi/internal/compiler/mir/ir"
	"kigumi/internal/devkit/mirfixture"
)

const addrSrc = `
type Pt = {
    pub mut x Int
    pub mut y Int
}

type Wrap = {
    pub mut a [Pt; 3]
    pub mut k Int
}

fn fill(a: &mut [Int; 4], v: Int) {
    a[0] = v
    a[3] = v + 1
}

fn caller() -> Int {
    let mut z: [Int; 4] = [0; 4]
    fill(&mut z, 5)
    z[3]
}

fn twist(w: &mut Wrap) {
    w.a[0] = w.a[1]
    w.a[2].x = w.k
}

fn Wrap.bump(mut self) {
    self.k = self.k + 1
}

fn viaClosure(a: &mut [Int; 4]) -> Int {
    let f = (x: &mut [Int; 4]) => { x[0] = 1
 x[0] }
    f(a)
}

fn use() -> Int {
    let mut w = Wrap { a: [Pt { x: 1, y: 2 }; 3], k: 1 }
    twist(&mut w)
    w.bump()
    w.k
}

fn main() -> Void! {}
`

func TestPlanAddrHoldsABorrowInPlace(t *testing.T) {
	p := mirfixture.Planned(t, addrSrc)
	g := mirfixture.FuncNamed(t, p, "main.fill")
	if g.DSig == nil || g.DSig.Ref(0) != midir.ByMutRef || g.DSig.Ref(1) != midir.ByValue || !g.IsAddr(g.Params[0]) {
		t.Fatalf("fill does not take its array by address:\n%s", p.Dump())
	}
	f := mirfixture.FuncNamed(t, p, "main.caller")
	b, ok := mirfixture.FirstOp(f, midir.OpBorrow)
	if !ok || !f.IsAddr(b.Dst) || !f.IsDirect(b.Args[0]) {
		t.Fatalf("the borrow is not an address of an inline local:\n%s", p.Dump())
	}
	if n := mirfixture.CountOp(f, midir.OpBoxDirect) + mirfixture.CountOp(f, midir.OpLoadBox); n != 0 {
		t.Errorf("the call crosses %d times:\n%s", n, p.Dump())
	}
}

func TestPlanAddrWritesThroughAChainInPlace(t *testing.T) {
	p := mirfixture.Planned(t, addrSrc)
	f := mirfixture.FuncNamed(t, p, "main.twist")
	if f.DSig == nil || f.DSig.Ref(0) != midir.ByMutRef {
		t.Fatalf("twist does not take its record by address:\n%s", p.Dump())
	}
	set, ok := mirfixture.FirstOp(f, midir.OpSetField)
	if !ok || !f.IsAddr(set.Args[0]) {
		t.Errorf("the element a field is written through is not held by address:\n%s", p.Dump())
	}
	if n := mirfixture.CountOp(f, midir.OpBoxDirect); n != 0 {
		t.Errorf("the chain boxes %d times:\n%s", n, p.Dump())
	}
}

func TestPlanAddrTakesAMutReceiverByAddress(t *testing.T) {
	p := mirfixture.Planned(t, addrSrc)
	g := mirfixture.FuncNamed(t, p, "main.Wrap.bump")
	if g.DSig == nil || g.DSig.Ref(0) != midir.ByMutRef {
		t.Fatalf("a write-back receiver is not taken by address:\n%s", p.Dump())
	}
	f := mirfixture.FuncNamed(t, p, "main.use")
	if n := mirfixture.CountOp(f, midir.OpBoxDirect) + mirfixture.CountOp(f, midir.OpStoreBack); n != 0 {
		t.Errorf("the receiver crosses %d times:\n%s", n, p.Dump())
	}
}

func TestPlanAddrKeepsAReferenceACallbackReceivesBoxed(t *testing.T) {
	p := mirfixture.Planned(t, addrSrc)
	f := mirfixture.FuncNamed(t, p, "main.viaClosure")
	if f.IsAddr(f.Params[0]) || f.DSig != nil && f.DSig.Ref(0) != midir.ByValue {
		t.Errorf("a reference handed to a closure is held by address:\n%s", p.Dump())
	}
}

func TestPlanAddrEntryCopiesInAndWritesBack(t *testing.T) {
	p := mirfixture.Planned(t, addrSrc)
	g := mirfixture.FuncNamed(t, p, "main.fill")
	if g.Entry == nil {
		t.Fatalf("fill has no boxed entry:\n%s", p.Dump())
	}
	if mirfixture.CountOp(g.Entry, midir.OpLoadBox) != 1 || mirfixture.CountOp(g.Entry, midir.OpStoreBack) != 1 {
		t.Errorf("the entry does not copy the array in and write it back:\n%s", p.Dump())
	}
}
