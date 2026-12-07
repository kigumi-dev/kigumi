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
	return e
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
