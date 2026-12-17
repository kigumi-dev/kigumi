package verify_test

import (
	"testing"

	"kigumi/internal/compiler/mir"
	midir "kigumi/internal/compiler/mir/ir"
	mirplan "kigumi/internal/compiler/mir/plan"
	mirverify "kigumi/internal/compiler/mir/verify"
	"kigumi/internal/compiler/sem"
	"kigumi/internal/devkit/mirfixture"
)

const genericCellSrc = `
fn apply[F: FnMut[fn() -> Void]](mut f: F) {
    f()
}

fn regen[T](a: T, mk: fn() -> T) -> T {
    let mut x = a
    apply(() => {
        x = mk()
    })
    x
}

fn swapIn[T](a: T, b: T) -> T {
    let mut x = a
    {
        let r = &mut x
        *r = b
    }
    x
}

fn two() -> Int { 2 }

let _ = regen(1, two)
let _ = swapIn(1, 2)
`

func TestVerifyCellTakeInCopyInstance(t *testing.T) {
	t.Parallel()
	p := mirfixture.Built(t, genericCellSrc)
	passes := []mirplan.Transform{{Name: "plan-rc", Run: mirplan.RC}, {Name: "specialize", Run: mirplan.Specialize}}
	if err := mirplan.Apply(p, passes...); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"main.regen[Int]", "main.swapIn[Int]"} {
		if mirfixture.CountOp(mirfixture.FuncNamed(t, p, name), midir.OpCellTake) == 0 {
			t.Errorf("%s has no celltake left to verify", name)
		}
	}
}

const heldCellSrc = `
fn count() -> Int {
    let mut n = 1
    let mut bump = () => {
        n += 1
    }
    bump()
    bump()
    n
}
`

func TestVerifyCellTakeWhileHeld(t *testing.T) {
	t.Parallel()
	runRuleCases(t, heldCellSrc, false, []ruleCase{
		{"take before the holding closure runs", "main.count", "cellops", "celltake empties %n while %bump, a closure holding it, may still run", func(t *testing.T, p *mir.Program, f *midir.Func) {
			insertBefore(t, f, func(in midir.Inst) bool { return in.Op == midir.OpCallValue }, takeOf(t, f, "n"))
		}},
	})
	p := mirfixture.Built(t, heldCellSrc)
	f := mirfixture.FuncNamed(t, p, "main.count")
	n := mirfixture.LocalNamed(t, f, "n")
	insertBefore(t, f, func(in midir.Inst) bool { return in.Op == midir.OpDrop && in.Args[0] == n }, takeOf(t, f, "n"))
	if err := mirverify.Program(p); err != nil {
		t.Fatalf("a take after the closure's last call: %v", err)
	}
}

func takeOf(t *testing.T, f *midir.Func, name string) midir.Inst {
	t.Helper()
	return midir.Inst{Op: midir.OpCellTake, Dst: addLocal(f, "taken", sem.TyI64), Args: []midir.LocalID{mirfixture.LocalNamed(t, f, name)}}
}

func insertBefore(t *testing.T, f *midir.Func, at func(midir.Inst) bool, in midir.Inst) {
	t.Helper()
	for bi := range f.Blocks {
		for k, cur := range f.Blocks[bi].Insts {
			if at(cur) {
				f.Blocks[bi].Insts = append(f.Blocks[bi].Insts[:k], append([]midir.Inst{in}, f.Blocks[bi].Insts[k:]...)...)
				return
			}
		}
	}
	t.Fatalf("%s has no such instruction", f.Name)
}
