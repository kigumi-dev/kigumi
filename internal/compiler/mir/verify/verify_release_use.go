package verify

import (
	midir "kigumi/internal/compiler/mir/ir"
)

// verifyReleaseUse rejects a read after a local was dropped or released in the
// same block. Cross-block release is left to the ownership rules: a block may
// reuse a temporary slot on a path that never released it.
func (p *verifier) verifyReleaseUse(f *midir.Func) *Error {
	released := make([]bool, len(f.Locals))
	for bid, blk := range f.Blocks {
		for i := range released {
			released[i] = false
		}
		for i, inst := range blk.Insts {
			for _, a := range inst.Args {
				if released[a] {
					return fail("release-use", midir.BlockID(bid), i, "reads %%%s after it was released", f.Locals[a].Name)
				}
			}
			if (inst.Op == midir.OpDrop || inst.Op == midir.OpRelease) && len(inst.Args) == 1 {
				a := inst.Args[0]
				if f.Locals[a].Cell {
					released[a] = true
				}
			}
			if inst.Op.Yields() {
				released[inst.Dst] = false
			}
		}
		for _, a := range blk.Term.Args {
			if released[a] {
				return fail("release-use", midir.BlockID(bid), len(blk.Insts), "terminator reads %%%s after it was released", f.Locals[a].Name)
			}
		}
	}
	return nil
}
