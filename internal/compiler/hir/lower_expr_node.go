package hir

import (
	"kigumi/internal/compiler/sem"
	"kigumi/internal/compiler/syntax"
)

// l.block already records the coercion on Block.Coercion, so the wrapping BlockExpr must not.
func (l *lowerer) expr(n syntax.NodeID) *Expr {
	e := l.exprRaw(n)
	if e.Kind != BlockExpr {
		e.Coercion = l.coercion(n)
	}
	return l.inserted(n, e)
}

// inserted lowers a borrow or copy the checker put in front of e's other coercions to the Borrow or Deref that `&e` or `*e` gets.
func (l *lowerer) inserted(n syntax.NodeID, e *Expr) *Expr {
	co := &e.Coercion
	if e.Kind == BlockExpr {
		co = &e.Block.Coercion
	}
	if len(co.Coerce) == 0 {
		return e
	}
	s := co.Coerce[0]
	kind := Borrow
	switch s.Kind {
	case sem.CoLendPlace:
		if step, ok := l.r.CopiedArg(l.f, n); ok && l.copied[n] {
			co.Coerce = append([]sem.CoStep{step}, co.Coerce[1:]...)
			return e
		}
	case sem.CoCopyOut:
		kind = Deref
	default:
		return e
	}
	if kind == Borrow && l.t.Kind(n) == syntax.DerefExpr {
		e = l.derefOperand(n)
	}
	out := &Expr{Kind: kind, Type: s.To, Loc: e.Loc, Node: n, Args: []*Expr{e}}
	if rest := co.Coerce[1:]; len(rest) > 0 {
		out.Coercion = Coercion{Coerce: rest, CoFrom: s.To, CoEnt: co.CoEnt}
	}
	*co = Coercion{}
	return out
}

func (l *lowerer) node(n syntax.NodeID, k ExprKind) *Expr {
	return &Expr{Kind: k, Type: l.typeOf(n), Loc: l.loc(n), Node: n}
}

func (l *lowerer) wrap(n, inner syntax.NodeID) *Expr {
	out := l.node(n, Wrap)
	out.Args = []*Expr{l.expr(inner)}
	return out
}

// A place `*r` is r itself, which projections reach through, as `*self` is the receiver; a value `*r` copies the referent out.
func (l *lowerer) deref(n syntax.NodeID, d syntax.DerefView) *Expr {
	if d.Flags()&syntax.FlagPlace != 0 {
		return l.wrap(n, d.Operand().ID())
	}
	if l.r.Types.Kind(l.typeOf(d.Operand().ID())) != sem.KRef {
		return l.exprRaw(d.Operand().ID())
	}
	out := l.node(n, Deref)
	out.Args = []*Expr{l.expr(d.Operand().ID())}
	return out
}

// derefPlace finds r under a projection base `(*r)`, which lowers to r itself so its HIR is the one `r.f` gets.
func (l *lowerer) derefPlace(n syntax.NodeID) (syntax.NodeID, bool) {
	deref := false
	for len(l.info.Coerce[n].Steps) == 0 {
		switch {
		case l.t.Kind(n) == syntax.Paren:
			n = l.t.View(n).AsParen().Inner().ID()
		case l.t.IsPlaceDeref(n):
			n, deref = l.t.View(n).AsDeref().Operand().ID(), true
		default:
			return n, deref
		}
	}
	return 0, false
}

// derefOperand lowers the `*r` of an inserted `&*r` as the place it is under an explicit `&`: r itself, as a borrow.
func (l *lowerer) derefOperand(n syntax.NodeID) *Expr {
	op := l.t.View(n).AsDeref().Operand().ID()
	out := l.node(n, Wrap)
	out.Type, out.Args = l.typeOf(op), []*Expr{l.expr(op)}
	return out
}
