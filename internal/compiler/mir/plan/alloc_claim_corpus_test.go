package plan_test

import (
	"testing"

	"kigumi/internal/compiler/mir"
	mirverify "kigumi/internal/compiler/mir/verify"
	"kigumi/internal/compiler/sem"
)

// A body the summary calls allocation-free holds no instruction that allocates once planned and the lend demotion has run.
func checkAllocFreeBodies(t *testing.T, res *sem.Result, prog *mir.Program) {
	t.Helper()
	if res.HasErrors() {
		t.Fatalf("planning broke a declaration:\n%s", res.Render())
	}
	// A lend planning boxed makes its body allocate after all; the claim pass tells sem before the summaries are read.
	mirverify.CheckAllocClaims(prog)
	for _, f := range prog.Funcs {
		if f.Ent == 0 || prog.InstanceOnly[f.Ent] || !res.Summary(f.Ent).Noalloc {
			continue
		}
		for _, blk := range f.Blocks {
			for _, in := range blk.Insts {
				if prog.InstAllocates(f, in) {
					t.Errorf("%s claims to be allocation-free but holds an allocating %s\n%s", f.Name, in.Op, prog.Dump())
					return
				}
			}
		}
	}
}
