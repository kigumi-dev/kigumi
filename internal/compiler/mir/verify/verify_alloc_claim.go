package verify

import midir "kigumi/internal/compiler/mir/ir"

// A box is reported as a diagnostic; a copy in a body the summary calls allocation-free is a compiler fault.
func (p *verifier) verifyAllocClaim(f *midir.Func) *Error {
	if f.Ent == 0 || p.InstanceOnly[f.Ent] {
		return nil
	}
	if !p.R.Summary(f.Ent).Noalloc {
		return nil
	}
	for bid, blk := range f.Blocks {
		for i, in := range blk.Insts {
			if !p.AllocCopy(f, in) {
				continue
			}
			t := p.CopiedType(f, in)
			if p.R.CopyIsConditional(f.Ent, t) {
				continue
			}
			return fail("alloc-claim", midir.BlockID(bid), i, "copies %s where the summary claims no allocation", p.R.TypeString(t))
		}
	}
	return nil
}
