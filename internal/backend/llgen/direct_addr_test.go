package llgen_test

import (
	"strings"
	"testing"
)

const addrIRSrc = `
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

fn twist(w: &mut Wrap) {
    w.a[0] = w.a[1]
    w.a[2].x = w.k
}

fn app(f: fn(&mut [Int; 4], Int) -> Void, a: &mut [Int; 4]) { f(a, 7) }

fn viaValue() -> Int {
    let mut z: [Int; 4] = [0; 4]
    app(fill, &mut z)
    z[0]
}

fn run() -> Int {
    let mut z: [Int; 4] = [0; 4]
    fill(&mut z, 5)
    let mut w = Wrap { a: [Pt { x: 1, y: 2 }; 3], k: 1 }
    twist(&mut w)
    z[3] + w.a[2].x
}

fn main() -> Void! {}
`

func TestAddrParameterIsAPointerTheBodyWritesThrough(t *testing.T) {
	ir := emitIR(t, addrIRSrc)
	fill := fnBody(t, ir, "main.fill")
	if !strings.Contains(fill, "%l0 = getelementptr i8, ptr %p0, i64 0") {
		t.Errorf("the parameter is not bound to the caller's pointer:\n%s", fill)
	}
	for _, bad := range []string{"@rt_setindex(", "@rt_index(", "@rt_unbox", `@"kg.unbox.`} {
		if strings.Contains(fill, bad) {
			t.Errorf("fill goes through the runtime with %s:\n%s", bad, fill)
		}
	}
	twist := fnBody(t, ir, "main.twist")
	checkNoHeap(t, "main.twist", twist)
	if strings.Contains(twist, "@rt_setfield(") {
		t.Errorf("twist writes a box:\n%s", twist)
	}
}

func TestAddrBorrowPassesTheLocalsOwnStorage(t *testing.T) {
	ir := emitIR(t, addrIRSrc)
	run := fnBody(t, ir, "main.run")
	checkNoHeap(t, "main.run", run)
	for _, bad := range []string{`@"kg.box.`, "@rt_builtin(", "@rt_cell("} {
		if strings.Contains(run, bad) {
			t.Errorf("run boxes a local to lend it with %s:\n%s", bad, run)
		}
	}
	if strings.Count(run, `call ptr @"main.fill"(ptr %l`) != 1 {
		t.Errorf("fill is not handed a pointer to a frame slot:\n%s", run)
	}
}

func TestAddrEntryCopiesInAndStoresBack(t *testing.T) {
	ir := emitIR(t, addrIRSrc)
	if !strings.Contains(ir, `define internal void @"kg.stb.`) {
		t.Fatalf("no write-back helper for a boxed caller of a by-address parameter:\n%s", ir)
	}
}
