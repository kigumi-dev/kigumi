package mir_test

import (
	"testing"

	"kigumi/internal/compiler/mir"
	midir "kigumi/internal/compiler/mir/ir"
	"kigumi/internal/compiler/sem"
	"kigumi/internal/devkit/mirfixture"
)

func TestElidedCopyRejectedAfterDrop(t *testing.T) {
	f := &midir.Func{
		Direct: []bool{true, true, true},
		Locals: []midir.Local{{Type: 1}, {Type: 1}, {Type: 1}},
		Blocks: []midir.Block{{Insts: []midir.Inst{
			{Op: midir.OpCopy, Dst: 1, Args: []midir.LocalID{0}},
			{Op: midir.OpDrop, Args: []midir.LocalID{0}},
			{Op: midir.OpCall, Dst: 2, Args: []midir.LocalID{1}, Ent: 1},
		}}},
	}
	p := &mir.Program{ByEnt: map[sem.EntityID]*midir.Func{1: {}}}
	got := p.ElidedCopies(f, func(*midir.Func, int) bool { return true })
	if len(got) != 0 {
		t.Fatalf("elided copy across a drop: %v", got)
	}
}

func TestElidedCopyWithoutDropStillEliminates(t *testing.T) {
	f := &midir.Func{
		Direct: []bool{true, true, true},
		Locals: []midir.Local{{Type: 1}, {Type: 1}, {Type: 1}},
		Blocks: []midir.Block{{Insts: []midir.Inst{
			{Op: midir.OpCopy, Dst: 1, Args: []midir.LocalID{0}},
			{Op: midir.OpCall, Dst: 2, Args: []midir.LocalID{1}, Ent: 1},
		}}},
	}
	p := &mir.Program{ByEnt: map[sem.EntityID]*midir.Func{1: {}}}
	got := p.ElidedCopies(f, func(*midir.Func, int) bool { return true })
	if got[1] != 0 {
		t.Fatalf("safe copy was not elided: %v", got)
	}
}

func TestConditionalDeferMoveKeepsOwnershipValid(t *testing.T) {
	// The path that skips the defer's consume still owns x, and the move path
	// consumes it; the MIR must verify in both cases.
	mirfixture.Built(t, `
type Item = { label String }
fn consume(x: Item) {}
fn f(cond: Bool) {
    let x = Item { label: "x" }
    defer { if cond { consume(x) } }
    print "work"
}
let _ = f(true)
`)
}

func TestNestedConditionalDeferMoveKeepsDrop(t *testing.T) {
	// A nested then-move inside an else branch must not mark x moved on every
	// path to scope exit.
	p := mirfixture.Built(t, `
type Item = { label String }
fn consume(x: Item) {}
fn f(cond: Bool, other: Bool) {
    let x = Item { label: "x" }
    defer { if cond { consume(x) } else { if other { print "x" } } }
    print "work"
}
let _ = f(true, false)
`)
	f := mirfixture.FuncNamed(t, p, "main.f")
	x := mirfixture.LocalNamed(t, f, "x")
	for _, blk := range f.Blocks {
		for _, in := range blk.Insts {
			if in.Op == midir.OpDrop && len(in.Args) > 0 && in.Args[0] == x {
				return
			}
		}
	}
	t.Fatalf("a nested conditional defer move skipped x's scope drop:\n%s", p.Dump())
}
