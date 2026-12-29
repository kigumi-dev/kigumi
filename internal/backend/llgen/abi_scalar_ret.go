package llgen

import (
	"slices"

	midir "kigumi/internal/compiler/mir/ir"
)

func (e *emitter) returnsInRegister(f *midir.Func, regs map[midir.LocalID]scalarInfo) bool {
	live := reachableBlocks(f)
	for id, blk := range f.Blocks {
		if !live[midir.BlockID(id)] || blk.Term.Op != midir.TermReturn {
			continue
		}
		l := blk.Term.Args[0]
		if _, ok := regs[l]; !ok || !e.rawOrLiteral(f, l, map[midir.LocalID]bool{}) {
			return false
		}
	}
	return true
}

func (e *emitter) rawOrLiteral(f *midir.Func, l midir.LocalID, seen map[midir.LocalID]bool) bool {
	if seen[l] {
		return true
	}
	seen[l] = true
	if slices.Contains(f.Params, l) {
		return e.raw[l]
	}
	for _, blk := range f.Blocks {
		for _, in := range blk.Insts {
			if !in.Op.Yields() || in.Dst != l || in.Op == midir.OpConst || e.rawDef(f, in, e.raw) {
				continue
			}
			if !copyLike(in.Op) || !e.rawOrLiteral(f, in.Args[0], seen) {
				return false
			}
		}
	}
	return true
}

func reachableBlocks(f *midir.Func) map[midir.BlockID]bool {
	live := map[midir.BlockID]bool{0: true}
	work := []midir.BlockID{0}
	for len(work) > 0 {
		b := work[len(work)-1]
		work = work[:len(work)-1]
		for _, t := range f.Blocks[b].Term.Targets {
			if !live[t] {
				live[t] = true
				work = append(work, t)
			}
		}
	}
	return live
}
