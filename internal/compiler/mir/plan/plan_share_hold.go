package plan

import (
	"cmp"
	"maps"
	"slices"

	midir "kigumi/internal/compiler/mir/ir"
	"kigumi/internal/compiler/sem"
)

// holdProjections copies a value projected out of a place right where it is read when a write into the place
// comes before the value is handed over; the callee would otherwise read the written storage.
func (p *planner) holdProjections(fs []*midir.Func, s *shareSummary) bool {
	changed := false
	for _, f := range fs {
		if held := s.facts[f].heldProjections(); len(held) > 0 {
			p.holdAt(f, held)
			changed = true
		}
	}
	return changed
}

func (w *shareFacts) heldProjections() map[Point]midir.LocalID {
	var held map[Point]midir.LocalID
	for b, blk := range w.blocks {
		for k, in := range blk.Insts {
			at := Point{b, k}
			if !w.valueProjection(in) || !w.handedOverByValue(in.Dst) || !w.writtenWhileHeld(in.Dst, at) {
				continue
			}
			if held == nil {
				held = map[Point]midir.LocalID{}
			}
			held[at] = in.Dst
		}
	}
	return held
}

func (w *shareFacts) valueProjection(in midir.Inst) bool {
	if in.Op != midir.OpField && in.Op != midir.OpIndex && in.Op != midir.OpPayload || w.f.Locals[in.Dst].Ent != 0 || len(w.defs[in.Dst]) != 1 {
		return false
	}
	t := w.f.Locals[in.Dst].Type
	return w.p.R.Types.Kind(t) != sem.KRef && w.p.copyable(t) && w.writable(in.Dst)
}

func (w *shareFacts) handedOverByValue(v midir.LocalID) bool {
	uses := w.uses[v]
	if len(uses) == 0 {
		return false
	}
	for _, u := range uses {
		if u.term || !w.p.valueSlot(w.f, w.inst(u.at), u.i) {
			return false
		}
	}
	return true
}

func (p *planner) valueSlot(f *midir.Func, in midir.Inst, i int) bool {
	switch in.Op {
	case midir.OpRecord, midir.OpVariant, midir.OpArray:
		return true
	case midir.OpCall, midir.OpCallValue:
		if in.Op == midir.OpCallValue && i == 0 || p.lentReceiver(in, i) || p.LentByType(f, &in, i) {
			return false
		}
		pt, ok := p.DeclaredParam(in, i)
		return !ok || p.R.Types.Kind(pt) != sem.KRef
	}
	return false
}

// holdAt reads each projection into a fresh copy right after it and hands the copy to the later uses.
func (p *planner) holdAt(f *midir.Func, held map[Point]midir.LocalID) {
	points := slices.SortedFunc(maps.Keys(held), func(a, b Point) int {
		return cmp.Or(cmp.Compare(a.Block, b.Block), cmp.Compare(a.Inst, b.Inst))
	})
	copies := map[midir.LocalID]midir.LocalID{}
	for _, pt := range points {
		copies[held[pt]] = newTemp(f, f.Locals[held[pt]].Type)
	}
	swap := func(args []midir.LocalID) []midir.LocalID {
		out := append([]midir.LocalID(nil), args...)
		for i, a := range out {
			if c, ok := copies[a]; ok {
				out[i] = c
			}
		}
		return out
	}
	for b := range f.Blocks {
		blk := &f.Blocks[b]
		insts := make([]midir.Inst, 0, len(blk.Insts)+1)
		for k, in := range blk.Insts {
			in.Args = swap(in.Args)
			insts = append(insts, in)
			if v, ok := held[Point{b, k}]; ok {
				insts = append(insts, midir.Inst{Op: midir.OpShare, Dst: copies[v], Args: []midir.LocalID{v}, Copy: true, IfWritable: p.R.WritableByParam(f.Locals[v].Type), Own: true, Node: in.Node})
			}
		}
		blk.Insts = insts
		blk.Term.Args = swap(blk.Term.Args)
	}
}
