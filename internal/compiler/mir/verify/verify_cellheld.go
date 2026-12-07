package verify

import (
	midir "kigumi/internal/compiler/mir/ir"
	"kigumi/internal/compiler/sem"
)

// verifyCellHeld rejects a celltake of a cell this frame owns while a closure value holding that cell is still used
// later; a holder handed to a call or stored in an aggregate is the borrow checker's to follow.
func (p *verifier) verifyCellHeld(f *midir.Func) *Error {
	holds := p.cellHolders(f)
	if len(holds) == 0 {
		return nil
	}
	liveOut := holderLiveness(f, holds)
	for bid, blk := range f.Blocks {
		live := map[midir.LocalID]bool{}
		for h := range liveOut[bid] {
			live[h] = true
		}
		markHolderUses(blk.Term.Args, holds, live)
		for i := len(blk.Insts) - 1; i >= 0; i-- {
			in := blk.Insts[i]
			if in.Op == midir.OpCellTake {
				if h, ok := liveHolder(f, live, holds, in.Args[0]); ok {
					return fail("cellops", midir.BlockID(bid), i, "celltake empties %%%s while %%%s, a closure holding it, may still run", f.Locals[in.Args[0]].Name, f.Locals[h].Name)
				}
			}
			if in.Op.Yields() {
				delete(live, in.Dst)
			}
			if in.Op != midir.OpDrop {
				markHolderUses(in.Args, holds, live)
			}
		}
	}
	return nil
}

func liveHolder(f *midir.Func, live map[midir.LocalID]bool, holds map[midir.LocalID]map[midir.LocalID]bool, c midir.LocalID) (midir.LocalID, bool) {
	for h := range f.Locals {
		if id := midir.LocalID(h); live[id] && holds[id][c] {
			return id, true
		}
	}
	return 0, false
}

// cellHolders maps each closure value, and each copy of one, to the owned cells it captured.
func (p *verifier) cellHolders(f *midir.Func) map[midir.LocalID]map[midir.LocalID]bool {
	holds := map[midir.LocalID]map[midir.LocalID]bool{}
	for changed := true; changed; {
		changed = false
		for _, blk := range f.Blocks {
			for _, in := range blk.Insts {
				switch in.Op {
				case midir.OpClosure:
					for _, a := range in.Args {
						if p.ownsCell(f, a) && !holds[in.Dst][a] {
							addHeld(holds, in.Dst, a)
							changed = true
						}
					}
				case midir.OpCopy, midir.OpMove, midir.OpAlias, midir.OpShare:
					for c := range holds[in.Args[0]] {
						if !holds[in.Dst][c] {
							addHeld(holds, in.Dst, c)
							changed = true
						}
					}
				}
			}
		}
	}
	return holds
}

func addHeld(holds map[midir.LocalID]map[midir.LocalID]bool, h, c midir.LocalID) {
	if holds[h] == nil {
		holds[h] = map[midir.LocalID]bool{}
	}
	holds[h][c] = true
}

func holderLiveness(f *midir.Func, holds map[midir.LocalID]map[midir.LocalID]bool) []map[midir.LocalID]bool {
	n := len(f.Blocks)
	liveIn, liveOut := make([]map[midir.LocalID]bool, n), make([]map[midir.LocalID]bool, n)
	for changed := true; changed; {
		changed = false
		for bid := n - 1; bid >= 0; bid-- {
			out := map[midir.LocalID]bool{}
			for _, t := range f.Blocks[bid].Term.Targets {
				for h := range liveIn[t] {
					out[h] = true
				}
			}
			live := map[midir.LocalID]bool{}
			for h := range out {
				live[h] = true
			}
			markHolderUses(f.Blocks[bid].Term.Args, holds, live)
			for i := len(f.Blocks[bid].Insts) - 1; i >= 0; i-- {
				in := f.Blocks[bid].Insts[i]
				if in.Op.Yields() {
					delete(live, in.Dst)
				}
				if in.Op != midir.OpDrop {
					markHolderUses(in.Args, holds, live)
				}
			}
			if len(out) != len(liveOut[bid]) || len(live) != len(liveIn[bid]) {
				liveOut[bid], liveIn[bid], changed = out, live, true
			}
		}
	}
	return liveOut
}

func markHolderUses(args []midir.LocalID, holds map[midir.LocalID]map[midir.LocalID]bool, live map[midir.LocalID]bool) {
	for _, a := range args {
		if holds[a] != nil {
			live[a] = true
		}
	}
}

// ownsCell is a named cell this frame made, or a capture its closure took by move into a cell of its own.
func (p *verifier) ownsCell(f *midir.Func, l midir.LocalID) bool {
	loc := f.Locals[l]
	return loc.Ent != 0 && loc.Cell && !loc.Borrowed && (madeHere(f, l) || p.takenCapture(f, l))
}

func (p *verifier) takenCapture(f *midir.Func, l midir.LocalID) bool {
	if f.Ent == 0 || int(f.Ent) >= len(p.R.Entities) || p.R.Entity(f.Ent).Kind != sem.EntClosure {
		return false
	}
	for i, cp := range p.R.Closure(f.Ent).Captures {
		if i < len(f.Params) && f.Params[i] == l {
			return cp.Mode == sem.CapMove
		}
	}
	return false
}
