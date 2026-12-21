package sem

import (
	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/token"
)

// gluedOperator lists the infix tokens a user operator such as `**`, `+*` or `<*>` would have started with.
var gluedOperator = map[token.Kind]bool{token.Star: true, token.Plus: true, token.Percent: true, token.Lt: true, token.Gt: true, token.Caret: true, token.Operator: true}

// synthDeref types `*e`. As a value it copies the referent out; in place position it is e itself, through which projections and assignment already reach the referent.
func (c *checker) synthDeref(n syntax.NodeID) TypeID {
	d := c.t.View(n).AsDeref()
	op := d.Operand().ID()
	place := d.Flags()&syntax.FlagPlace != 0
	var t TypeID
	switch inner := c.stripParens(op); {
	case c.t.Kind(inner) == syntax.DerefExpr && !c.t.IsPlaceDeref(inner):
		t = c.synthDerefRef(inner)
	case place:
		t = c.synthPlace(op)
	default:
		t = c.synthRead(op)
	}
	rt := c.vars.resolve(t)
	elem := c.r.Types.Node(rt).Elem
	switch k := c.r.Types.Kind(rt); {
	case k == KRef:
	case k == KPoison:
		return TyPoison
	case c.borrowedSelf(op):
		elem = rt
	case k == KPtr:
		c.errAt(n, cDerefRawPointer)
		return TyPoison
	default:
		c.reportDerefNotBorrow(n, rt)
		return TyPoison
	}
	if place {
		return t
	}
	if c.r.Types.Kind(c.vars.resolve(elem)) == KRef {
		return c.notSupported(n, "reading a borrow out of a borrow with `*` other than as `**r`")
	}
	if !c.isCopyType(elem) {
		c.errAt(n, cMoveOutOfBorrow, elem)
	}
	return elem
}

// synthDerefRef types the inner `*rr` of `**rr` or `(**rr).f`: the shared borrow it reads is read through at once, so it
// is never bound or kept; a `&mut` read out of a borrow stays rejected, since the outer one may be shared.
func (c *checker) synthDerefRef(n syntax.NodeID) TypeID {
	t := c.vars.resolve(c.synthRead(c.t.View(n).AsDeref().Operand().ID()))
	if c.r.Types.Kind(t) != KRef {
		return c.setType(n, c.synthDeref(n))
	}
	elem := c.vars.resolve(c.r.Types.Node(t).Elem)
	switch {
	case c.r.Types.Kind(elem) != KRef:
		return c.setType(n, c.synthDeref(n))
	case c.r.Types.RefMut(elem):
		return c.setType(n, c.notSupported(n, "reading a `&mut` out of a borrow with `*`"))
	}
	return c.setType(n, elem)
}

// borrowedSelf reports a `self` or `mut self` receiver, which the checker types as Self but the caller lends as `&Self` / `&mut Self`.
func (c *checker) borrowedSelf(n syntax.NodeID) bool {
	ent, ok := c.identPlaceEnt(n)
	if !ok || c.t.Kind(c.t.Unparen(n)) != syntax.Ident {
		return false
	}
	return c.r.Entities[ent].Flags&EfSelf != 0 && c.r.Entities[ent].Flags&EfMove == 0
}

// derefTarget checks the `*r` of `*r = v` and returns r, the binding the existing whole-referent write goes through.
func (c *checker) derefTarget(lhs syntax.NodeID) (syntax.NodeID, bool) {
	if !c.t.IsPlaceDeref(c.stripParens(lhs)) {
		return lhs, true
	}
	if c.synthPlace(lhs) == TyPoison {
		return 0, false
	}
	r := c.t.Unparen(lhs)
	if c.borrowedSelf(r) {
		return r, true
	}
	if !c.isIdentPlace(r) {
		c.errAt(lhs, cDerefAssignPlace)
		return 0, false
	}
	if !c.r.Types.RefMut(c.vars.resolve(c.info.Types[r])) {
		c.reportImmutableBase(r)
		return 0, false
	}
	return r, true
}

// derefBorrowElem types the `*r` of `&*r`, which for `r: &T` is r itself. Through a `&mut` it stays rejected: the borrow
// checker ties a reborrow of a `&mut` to it only as a call argument, so a named one could outlive a write through r.
func (c *checker) derefBorrowElem(n, inner syntax.NodeID, mut bool, t TypeID) (TypeID, bool) {
	d := c.stripParens(inner)
	if !c.t.IsPlaceDeref(d) {
		return t, true
	}
	rt := c.vars.resolve(t)
	op := c.t.View(d).AsDeref().Operand()
	if c.borrowedSelf(op.ID()) {
		return rt, true
	}
	if c.r.Types.Kind(rt) != KRef {
		return rt, rt != TyPoison
	}
	if mut || c.r.Types.RefMut(rt) {
		name := "this expression"
		if c.t.Kind(op.ID()) == syntax.Ident {
			name = op.Tok().Text()
		}
		c.errAt(n, cDerefBorrow, name, name)
		return TyPoison, false
	}
	return c.r.Types.Node(rt).Elem, true
}

// reportDerefNotBorrow names the user operator a `*` glued to the operator before it was probably meant to continue (`a ** b`).
func (c *checker) reportDerefNotBorrow(n syntax.NodeID, t TypeID) {
	d, ok := c.r.diagAt(c.f, n, cDerefNotBorrow, t)
	if !ok {
		return
	}
	if tok := c.t.View(n).Tok(); !tok.Token().HasSpaceBefore() && tok.Index() > 0 {
		if prev := c.t.Toks[tok.Index()-1]; gluedOperator[prev.Kind] {
			d.Help = []string{"`*` cannot follow another character in an operator token, so `" + c.t.TokText(tok.Index()-1) + "*` is `" + c.t.TokText(tok.Index()-1) + "` followed by a deref `*`"}
		}
	}
	c.r.emitDiag(c.f, d)
}
