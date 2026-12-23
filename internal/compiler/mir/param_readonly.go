package mir

import (
	"slices"

	midir "kigumi/internal/compiler/mir/ir"
)

// ReadOnlyParam reports a direct parameter g only reads, so a caller can lend its storage.
func (p *Program) ReadOnlyParam(g *midir.Func, i int) bool {
	if g.Async || g.DSig == nil || i >= len(g.Params) || g.DSig.Param(i) == 0 || g.DSig.Ref(i) != midir.ByValue || !g.IsDirect(g.Params[i]) {
		return false
	}
	prm := g.Params[i]
	counted := p.R.CountedAgg(g.DSig.Param(i))
	if counted && slices.Contains(g.PanicDrop, prm) {
		return false
	}
	for _, blk := range g.Blocks {
		for _, in := range blk.Insts {
			if in.Op.Yields() && in.Dst == prm {
				return false
			}
			for k, a := range in.Args {
				if a == prm && (!p.readsParam(in, k, counted) || in.Op.Yields() && g.IsAddr(in.Dst)) {
					return false
				}
			}
		}
		if counted && slices.Contains(blk.Term.Args, prm) {
			return false
		}
	}
	return true
}

func (p *Program) readsParam(in midir.Inst, k int, counted bool) bool {
	if counted {
		switch in.Op {
		case midir.OpIndex, midir.OpDrop, midir.OpRelease:
			return k == 0
		case midir.OpBuiltin:
			return k == 0 && (in.Str == "iter.len" || in.Str == "iter.at" || in.Str == "iter.at_ref")
		}
		return false
	}
	switch in.Op {
	case midir.OpBorrow, midir.OpNewCell:
		return false
	case midir.OpSetIndex, midir.OpSetField:
		return k != 0
	case midir.OpBuiltin:
		return in.Str != "iter.at_move" || k != 0
	}
	return true
}
