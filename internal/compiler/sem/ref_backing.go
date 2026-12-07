package sem

import "kigumi/internal/compiler/syntax"

// noteRefBacking records the bare local a `let`-bound `&mut T` borrows: a whole write through the binding can land in
// that local's own storage, which a binding of a field, an element or a call result has none of.
func (c *checker) noteRefBacking(init syntax.NodeID, local EntityID, mut bool) {
	if mut || !c.r.wholeRefBinding(c.r.Entities[local].Type) {
		return
	}
	n := c.t.Unparen(init)
	if c.t.Kind(n) != syntax.BorrowExpr {
		return
	}
	v := c.t.View(n).AsBorrow()
	if v.Flags()&syntax.FlagMut == 0 || c.t.Kind(c.t.Unparen(v.Operand().ID())) != syntax.Ident {
		return
	}
	owner, ok := c.identPlaceEnt(v.Operand().ID())
	if !ok || c.r.Entities[owner].Flags&EfSelf != 0 || c.r.Types.Kind(c.vars.resolve(c.r.Entities[owner].Type)) == KRef {
		return
	}
	if c.r.refBackings == nil {
		c.r.refBackings = map[EntityID]EntityID{}
	}
	c.r.refBackings[local] = owner
}

// backRefCells turns the owner of each `let` binding that needs a cell into a cell local the binding aliases.
func (r *Result) backRefCells() {
	r.refCellBacked, r.refCellOwners = map[EntityID]bool{}, map[EntityID]bool{}
	for l, owner := range r.refBackings {
		if r.refCellParams[l] {
			r.Entities[owner].Flags |= EfAddrTaken
			r.refCellBacked[l], r.refCellOwners[owner] = true, true
		}
	}
}

// RefCellOwner reports a local a `let` binding's whole writes go into, so a `&mut` of it lends its own cell.
func (r *Result) RefCellOwner(ent EntityID) bool { return r.refCellOwners[ent] }
