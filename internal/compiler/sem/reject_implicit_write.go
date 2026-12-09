package sem

import (
	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/diag"
	"kigumi/internal/lang/token"
)

// rejectImplicitWrite reports `r = v` and `r += v` on a `&mut` binding, which only `*r` may write through.
func (c *checker) rejectImplicitWrite(n, lhs, rhs syntax.NodeID, target TypeID) bool {
	elem, ok := c.r.MutRefElem(c.vars.resolve(target))
	if !ok || !c.isIdentPlace(lhs) {
		return false
	}
	op := c.t.View(n).Tok().Text()
	if op != "=" {
		c.synth(rhs)
	} else if c.check(rhs, elem) == TyPoison {
		return true
	}
	name := c.placeText(lhs)
	sp := c.t.Span(lhs)
	fix := diag.Fix{Title: "Write through `" + name + "`", Loc: diag.At(c.t.File, token.Span{Start: sp.Start, End: sp.Start}), NewText: "*"}
	help := "write through the borrow with `*" + name + " " + op + " v`"
	d, ok := c.r.diagAt(c.f, lhs, cAssignImmutable, name, help)
	if !ok {
		return true
	}
	if ent, found := c.identPlaceEnt(lhs); found && c.r.Entities[ent].Flags&EfMut != 0 {
		d.Msg = "`" + name + "` is a mutable borrow; `" + name + " " + op + " v` would rebind it, but the value is not a borrow"
	}
	d.Fixes = append(d.Fixes, fix)
	c.r.emitDiag(c.f, d)
	return true
}
