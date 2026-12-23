package verify_test

import (
	"testing"

	"kigumi/internal/compiler/mir"
	midir "kigumi/internal/compiler/mir/ir"
	mirverify "kigumi/internal/compiler/mir/verify"
	"kigumi/internal/devkit/mirfixture"
)

const plainRefSrc = `
type Counter = { pub mut n Int }

fn Counter.tick(mut self) { self.n = self.n + 1 }

fn inner(x: &mut Counter) { x.tick() }

fn setNest(x: &mut Counter) {
    inner(x)
    *x = Counter { n: 10 }
}

let mut c = Counter { n: 0 }
setNest(&mut c)
`

func TestVerifyPlainRefArgs(t *testing.T) {
	t.Parallel()
	runRuleCases(t, plainRefSrc, false, []ruleCase{
		{"cell param forwarded to a plain param", "main.setNest", "plainref", "to a parameter that takes its `&mut` as the referent", func(t *testing.T, p *mir.Program, f *midir.Func) {
			call := nth(t, f, midir.OpCall, 0)
			call.Args[0] = f.Params[0]
		}},
	})
}

const asyncCellSrc = `
type Counter = { pub mut n Int }

async fn drive(f: fn(&mut Counter) -> Int, x: &mut Counter) -> Int { f(x) }
`

func TestVerifyPlainRefAcceptsOwnedAsyncCells(t *testing.T) {
	t.Parallel()
	for _, plan := range []bool{false, true} {
		var p *mir.Program
		if plan {
			p = mirfixture.Planned(t, asyncCellSrc)
		} else {
			p = mirfixture.Built(t, asyncCellSrc)
		}
		f := mirfixture.FuncNamed(t, p, "main.drive")
		if !f.Async || mirfixture.CountOp(f, midir.OpRelease) == 0 && plan {
			t.Fatalf("main.drive is async=%v with %d releases; the case no longer exercises an owning frame", f.Async, mirfixture.CountOp(f, midir.OpRelease))
		}
		if err := mirverify.Program(p); err != nil {
			t.Errorf("plan=%v: an async frame owns its cell parameter and releases it: %v", plan, err)
		}
	}
}

func TestVerifyPlainRefRejectsBorrowedCellRelease(t *testing.T) {
	t.Parallel()
	runRuleCases(t, plainRefSrc, false, []ruleCase{
		{"sync body releases a cell parameter", "main.setNest", "plainref", "releases the cell %x it does not own", func(t *testing.T, p *mir.Program, f *midir.Func) {
			appendInst(f, midir.Inst{Op: midir.OpRelease, Args: []midir.LocalID{f.Params[0]}})
		}},
	})
}
