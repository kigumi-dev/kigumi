package plan

import (
	midir "kigumi/internal/compiler/mir/ir"
	"kigumi/internal/compiler/sem"
)

// In the boxed model, a write through one of these reaches the owner's
// storage, not a copy.
func readsForeign(op midir.Opcode) bool {
	switch op {
	case midir.OpCellGet, midir.OpIndex, midir.OpPayload, midir.OpUnbox, midir.OpGlobalGet, midir.OpField, midir.OpFieldMove:
		return true
	}
	return false
}

func foreignLocals(f *midir.Func, addr []bool) []bool { return foreignLocalsOf(f, addr, nil) }

// A name for the referent of a boxed reference shares the referent; tt is nil where plan-rc has no types.
func foreignLocalsOf(f *midir.Func, addr []bool, tt *sem.TypeTable) []bool {
	out := make([]bool, len(f.Locals))
	for changed := true; changed; {
		changed = false
		for _, blk := range f.Blocks {
			for _, in := range blk.Insts {
				if !in.Op.Yields() || out[in.Dst] || int(in.Dst) < len(addr) && addr[in.Dst] {
					continue
				}
				same := in.Op == midir.OpMove || in.Op == midir.OpAlias || (in.Op == midir.OpShare && !in.Copy)
				if readsForeign(in.Op) || elementAt(in) || (same && (out[in.Args[0]] || derefName(f, in, addr, tt))) {
					out[in.Dst], changed = true, true
				}
			}
		}
	}
	return out
}

// classifyDirect answers from the local's type alone, less the pinned
// locals; PlanDirect writes every disagreement out as a crossing.
func (p *planner) classifyDirect(f *midir.Func, pin []bool) []bool {
	out := make([]bool, len(f.Locals))
	cand := make([]bool, len(f.Locals))
	for i, l := range f.Locals {
		cand[i] = p.R.DirectAgg(l.Type) && !(f.Async && p.R.CountedAgg(l.Type))
		out[i] = cand[i] && !pin[i]
	}
	for i, prm := range f.Params {
		out[prm] = f.DSig.Param(i) != 0
	}
	for i, use := range p.directUses(f, cand) {
		if !use && !f.IsAddr(midir.LocalID(i)) {
			out[i] = false
		}
	}
	for i := range out {
		out[i] = out[i] || f.IsAddr(midir.LocalID(i))
	}
	return out
}

func derefName(f *midir.Func, in midir.Inst, addr []bool, tt *sem.TypeTable) bool {
	src := in.Args[0]
	return tt != nil && tt.Kind(f.Locals[src].Type) == sem.KRef && tt.Kind(f.Locals[in.Dst].Type) != sem.KRef && !(int(src) < len(addr) && addr[src])
}
