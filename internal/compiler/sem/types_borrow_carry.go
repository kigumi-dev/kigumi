package sem

import "slices"

// BorrowWrapper reports Option, Result and the tuples, the only types whose arguments may carry a borrow.
func (tt *TypeTable) BorrowWrapper(ent EntityID) bool {
	return ent != 0 && (ent == tt.optionEnt || ent == tt.resultEnt || tt.isTupleEnt(ent))
}

// CarriesBorrow reports a borrow, bare or inside Option, Result or a tuple: such a value follows a bare borrow's rules.
func (tt *TypeTable) CarriesBorrow(t TypeID) bool {
	n := tt.Node(t)
	switch {
	case n.Kind == KRef:
		return true
	case n.Kind == KNamed && tt.BorrowWrapper(n.Ent):
		return slices.ContainsFunc(n.Args, tt.CarriesBorrow)
	}
	return false
}

// WrapsBorrow reports an Option, Result or tuple carrying a borrow.
func (tt *TypeTable) WrapsBorrow(t TypeID) bool { return tt.Kind(t) != KRef && tt.CarriesBorrow(t) }

// LendsMut reports a value that is not Copy only because it carries a `&mut`, bare or inside Option, Result or
// a tuple: passing one to a parameter of the same shape reborrows it instead of moving it.
func (r *Result) LendsMut(t TypeID) bool {
	return !r.isCopy(t) && r.borrowsOrCopies(t)
}

func (r *Result) borrowsOrCopies(t TypeID) bool {
	n := r.Types.Node(t)
	switch {
	case n.Kind == KRef:
		return true
	case n.Kind == KNamed && r.Types.BorrowWrapper(n.Ent):
		return !slices.ContainsFunc(n.Args, func(a TypeID) bool { return !r.borrowsOrCopies(a) })
	}
	return r.isCopy(t)
}
