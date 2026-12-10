package plan

import (
	midir "kigumi/internal/compiler/mir/ir"
	"kigumi/internal/compiler/sem"
)

// wrappedBorrowSlot reports a bare borrow put in an Option, Result or tuple: unlike a `&'a T` field the slot is
// released with its holder, so a borrow holding no count, or one a named local still drops, takes its own.
func (p *planner) wrappedBorrowSlot(f *midir.Func, in midir.Inst, i int) bool {
	ent := in.Ent
	switch {
	case ent == 0:
		return false
	case in.Op == midir.OpVariant:
		ent = p.R.Entity(ent).Parent
	case in.Op != midir.OpRecord:
		return false
	}
	return p.R.Types.BorrowWrapper(ent) && p.R.Types.Kind(f.Locals[in.Args[i]].Type) == sem.KRef
}

func (p *planner) retainArg(f *midir.Func, in *midir.Inst, a midir.LocalID, out *[]midir.Inst) midir.LocalID {
	t := newTemp(f, f.Locals[a].Type)
	*out = append(*out, midir.Inst{Op: midir.OpShare, Dst: t, Args: []midir.LocalID{a}, Node: in.Node})
	return t
}

func (p *planner) reborrowedWrapper(in midir.Inst, t sem.TypeID) bool {
	return (in.Op == midir.OpCall || in.Op == midir.OpCallValue) && p.R.Types.WrapsBorrow(t) && p.R.LendsMut(t)
}
