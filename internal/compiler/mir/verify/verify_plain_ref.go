package verify

import (
	midir "kigumi/internal/compiler/mir/ir"
)

// verifyPlainRefArgs rejects a write-back cell handed to a parameter that takes its `&mut` as the referent, and a cell
// that is retained or released: only its owner's drop may release what a frame cell holds.
func (p *verifier) verifyPlainRefArgs(f *midir.Func) *Error {
	for bid, blk := range f.Blocks {
		for i, in := range blk.Insts {
			switch in.Op {
			case midir.OpShare, midir.OpRelease:
				a := in.Args[0]
				if p.wholeMutRef(f, a) && p.mustBeCell(f, a, map[midir.LocalID]bool{}) && (in.Op == midir.OpShare || !ownsCell(f, a)) {
					return fail("plainref", midir.BlockID(bid), i, "%s retains or releases the cell %%%s it does not own", in.Op, f.Locals[a].Name)
				}
			case midir.OpCall:
				callee := p.ByEnt[in.Ent]
				if callee == nil {
					continue
				}
				for k, a := range in.Args {
					if k >= len(callee.Params) || !p.wholeMutRef(callee, callee.Params[k]) || p.refCellParam(callee, callee.Params[k]) {
						continue
					}
					if p.mustBeCell(f, a, map[midir.LocalID]bool{}) {
						return fail("plainref", midir.BlockID(bid), i, "call hands the cell %%%s to a parameter that takes its `&mut` as the referent", f.Locals[a].Name)
					}
				}
			}
		}
	}
	return nil
}

func (p *verifier) wholeMutRef(f *midir.Func, l midir.LocalID) bool {
	if _, ok := p.R.MutRefElem(f.Locals[l].Type); !ok {
		return false
	}
	_, scalar := p.R.ScalarRefElem(f.Locals[l].Type)
	return !scalar
}

// mustBeCell reports a local that is a cell on every path, unlike canBeCell, which over-approximates.
func (p *verifier) mustBeCell(f *midir.Func, l midir.LocalID, seen map[midir.LocalID]bool) bool {
	if seen[l] {
		return true
	}
	seen[l] = true
	if isParam(f, l) {
		return p.refCellParam(f, l)
	}
	ys := p.yielders(f)[l]
	if len(ys) == 0 {
		return false
	}
	for _, in := range ys {
		switch in.Op {
		case midir.OpNewCell:
		case midir.OpAlias, midir.OpCopy, midir.OpMove:
			if !p.mustBeCell(f, in.Args[0], seen) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// ownsCell reports a cell whose release is its frame's owner drop: one the frame made, or a parameter of an async body,
// whose Future owns every argument (the same rule as verifyDropOwned).
func ownsCell(f *midir.Func, l midir.LocalID) bool {
	return madeHere(f, l) || f.Async && isParam(f, l)
}
