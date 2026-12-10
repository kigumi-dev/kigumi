package borrow

import (
	"slices"

	"kigumi/internal/compiler/sem"
)

// wrappedRelease reports an Option, Result or tuple whose drop only gives back counts: of its borrows, and of
// parts that run no drop code.
func (c *borrowCheck) wrappedRelease(t sem.TypeID) bool {
	tt := c.p.R.Types
	n := tt.Node(t)
	if n.Kind == sem.KNamed && tt.BorrowWrapper(n.Ent) {
		return !slices.ContainsFunc(n.Args, func(a sem.TypeID) bool { return !c.wrappedRelease(a) })
	}
	return c.inertType(t, map[sem.EntityID]bool{})
}

// copyReferents reports whether every borrow an Option, Result or tuple carries points at a Copy value.
func (c *borrowCheck) copyReferents(t sem.TypeID) bool {
	tt := c.p.R.Types
	n := tt.Node(t)
	switch {
	case n.Kind == sem.KRef:
		return c.p.R.IsCopy(n.Elem)
	case n.Kind == sem.KNamed && tt.BorrowWrapper(n.Ent):
		return !slices.ContainsFunc(n.Args, func(a sem.TypeID) bool { return !c.copyReferents(a) })
	}
	return true
}
