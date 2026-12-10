package borrow

import (
	midir "kigumi/internal/compiler/mir/ir"
	"kigumi/internal/compiler/sem"
)

// tempCopies maps each temporary defined once by a plain copy or alias to its source.
func tempCopies(f *midir.Func) map[midir.LocalID]midir.LocalID {
	out := map[midir.LocalID]midir.LocalID{}
	defs := map[midir.LocalID]int{}
	for _, blk := range f.Blocks {
		for _, in := range blk.Insts {
			if !in.Op.Yields() {
				continue
			}
			defs[in.Dst]++
			if (in.Op == midir.OpCopy || in.Op == midir.OpAlias) && !in.Share && f.Locals[in.Dst].Ent == 0 {
				out[in.Dst] = in.Args[0]
			}
		}
	}
	for l := range out {
		if defs[l] > 1 {
			delete(out, l)
		}
	}
	return out
}

// wrappedBinding is the named binding an Option, Result or tuple takes a's value from: moving a binding's `&mut`
// into one moves it out of the binding, as `let r2 = r` does.
func wrappedBinding(r *sem.Result, f *midir.Func, in midir.Inst, a midir.LocalID, copyOf map[midir.LocalID]midir.LocalID) (midir.LocalID, bool) {
	ent := in.Ent
	if in.Op == midir.OpVariant && ent != 0 {
		ent = r.Entity(ent).Parent
	}
	if !r.Types.BorrowWrapper(ent) {
		return 0, false
	}
	for seen := 0; f.Locals[a].Ent == 0 && seen < len(f.Locals); seen++ {
		src, ok := copyOf[a]
		if !ok {
			return 0, false
		}
		a = src
	}
	return a, f.Locals[a].Ent != 0
}
