package sem

import "kigumi/internal/compiler/syntax"

// consumer walks up through the nodes that only pass n's value on (parentheses, a block's tail, a branch or an
// arm) to the node that uses it, and ch, the child it is reached through; ret is true at a returned value.
func (w *carrierCheck) consumer(n syntax.NodeID) (p, ch syntax.NodeID, ret bool) {
	c := w.c
	ch = n
	for {
		p, ok := w.up(ch)
		if !ok {
			return 0, ch, w.body
		}
		switch c.t.Kind(p) {
		case syntax.Paren, syntax.Block, syntax.UnsafeExpr, syntax.MatchArm:
		case syntax.ExprStmt:
			blk, ok := w.up(p)
			if !ok || c.t.Kind(blk) != syntax.Block || c.t.View(blk).AsBlock().Tail().ID() != ch {
				return p, ch, false
			}
		case syntax.IfExpr:
			if ch == ifExpr(c.t, p).Cond {
				return p, ch, false
			}
		case syntax.IfLetExpr:
			if ch == ifLet(c.t, p).Init {
				return p, ch, false
			}
		case syntax.MatchExpr:
			if ch == c.t.View(p).AsMatch().Scrutinee().ID() {
				return p, ch, false
			}
		case syntax.ReturnExpr:
			return p, ch, true
		default:
			return p, ch, false
		}
		ch = p
	}
}

// up is n's parent, past the list nodes that only group children.
func (w *carrierCheck) up(n syntax.NodeID) (syntax.NodeID, bool) {
	p, ok := w.parent[n]
	for ok && w.c.t.Kind(p) == syntax.List {
		p, ok = w.parent[p]
	}
	return p, ok
}

// literal reports an Option, Result or tuple built in place: `Some(..)`, `Ok(..)`, `Err(..)`, `None` or `(.., ..)`.
func (w *carrierCheck) literal(n syntax.NodeID) bool {
	c := w.c
	n = c.t.Unparen(n)
	if c.t.Kind(n) == syntax.TupleLit {
		return true
	}
	info, ok := c.info.Calls[n]
	return ok && info.Kind == CallVariant && c.r.Types.BorrowWrapper(c.r.Entities[info.Callee].Parent) ||
		c.t.Kind(n) == syntax.Ident && c.r.Entities[c.info.Uses[n]].Kind == EntVariant
}

// callResult reports a function or method call, whose result the borrow checker ties to its arguments.
func (w *carrierCheck) callResult(n syntax.NodeID) bool {
	c := w.c
	switch info := c.info.Calls[c.t.Unparen(n)]; info.Kind {
	case CallFn, CallMethod, CallAssoc, CallFnValue, CallMethodValue:
		return true
	}
	return false
}
