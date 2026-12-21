package sem

import "kigumi/internal/compiler/syntax"

// copyOutSteps reads a Copy referent out of a `&T` or `&mut T` where T is wanted, as `*r` does.
func (c *checker) copyOutSteps(n syntax.NodeID, got, want TypeID) ([]CoStep, bool) {
	elem, ok := c.copyOutElem(n, got, want)
	if !ok || !c.copyOutType(elem, want) {
		return nil, false
	}
	c.vars.unify(elem, want)
	return []CoStep{{CoCopyOut, want}}, true
}

// copyOutType decides Copy on the referent, or on want when the referent is still open and want settles it.
func (c *checker) copyOutType(elem, want TypeID) bool {
	t := c.vars.resolve(elem)
	if c.r.Types.ContainsVar(t) {
		t = c.vars.resolve(want)
	}
	return !c.r.Types.ContainsVar(t) && c.isCopyType(t)
}

// copyOutElem is the referent of got when want names it; an open want is inferred as the borrow itself instead, and a
// borrow written right there with `&` was meant as one.
func (c *checker) copyOutElem(n syntax.NodeID, got, want TypeID) (TypeID, bool) {
	tt := c.r.Types
	g := tt.Node(got)
	if c.t.Kind(c.t.Unparen(n)) == syntax.BorrowExpr {
		return 0, false
	}
	switch tt.Kind(want) {
	case KRef, KUntyped, KPoison:
		return 0, false
	case KVar:
		if !c.vars.pendingIntLocal(want) {
			return 0, false
		}
	}
	if g.Kind != KRef || !c.vars.unifiable(g.Elem, want) {
		return 0, false
	}
	return g.Elem, true
}

// reportMoveOut names a move-only referent where its value was wanted, since only a Copy one is read out implicitly.
func (c *checker) reportMoveOut(n syntax.NodeID, got, want TypeID) bool {
	elem, ok := c.copyOutElem(n, got, want)
	if elem = c.vars.resolve(elem); !ok || c.copyOutType(elem, want) || c.r.Types.ContainsVar(elem) {
		return false
	}
	c.errAtHelp(n, "`"+c.typeText(elem)+"` "+c.moveOutHelp(elem), cMoveOutOfBorrow, elem)
	return true
}

// moveOutHelp names what to do instead of copying out: bound a generic, match an enum's borrow, borrow a record's field.
func (c *checker) moveOutHelp(elem TypeID) string {
	tt := c.r.Types
	switch n := tt.Node(elem); {
	case n.Kind == KParam:
		return "may be move-only, so a borrow of it is not copied out; bound it with `Copy` or use the value through `&`"
	case n.Kind == KNamed && c.r.typeDecl(n.Ent).Form == FormAdt:
		return "is move-only, so a borrow of it is not copied out; match on the borrow to use its payload through `&`"
	case n.Kind == KNamed && len(c.r.typeDecl(n.Ent).Fields) > 0:
		return "is move-only, so a borrow of it is not copied out; borrow a field or use the value through `&`"
	}
	return "is move-only, so a borrow of it is not copied out; use the value through `&`"
}

// lendHelp says why a value was not lent where a borrow of it was wanted: only a Copy value is lent implicitly, only
// shared, and only as itself, not as an interface view.
func (c *checker) lendHelp(want, got TypeID) string {
	tt := c.r.Types
	w := tt.Node(want)
	if w.Kind != KRef || tt.Kind(got) == KRef || tt.ContainsVar(got) && !c.vars.pendingIntLocal(got) {
		return ""
	}
	if tt.Kind(w.Elem) == KIface && w.Flags&flagMut == 0 && c.r.conforms(got, w.Elem, c.pkg).ok {
		return "a borrow viewed as an interface is never inserted; lend it with `&`"
	}
	if !c.vars.unifiable(got, w.Elem) {
		return ""
	}
	if w.Flags&flagMut != 0 {
		return "a `&mut` borrow is never inserted, since the write must be visible; lend it with `&mut`"
	}
	if c.isCopyType(got) || c.vars.pendingIntLocal(got) {
		return ""
	}
	return "`" + c.typeText(got) + "` is move-only, so a borrow of it is never inserted; lend it with `&`"
}
