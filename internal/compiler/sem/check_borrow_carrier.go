package sem

import "kigumi/internal/compiler/syntax"

// carrierCheck admits an Option, Result or tuple carrying a borrow only where its owner stays visible: a parameter,
// an immutable `let` of a call or a literal, a value consumed at once, or a returned value; anything else is E1583.
type carrierCheck struct {
	c      *checker
	parent map[syntax.NodeID]syntax.NodeID
	body   bool
}

func (c *checker) checkBorrowCarriers(root syntax.NodeID, body bool) {
	w := &carrierCheck{c: c, parent: map[syntax.NodeID]syntax.NodeID{}, body: body}
	c.walkNodes(root, func(n syntax.NodeID) {
		for ch := range c.t.View(n).Children() {
			w.parent[ch.ID()] = n
		}
	})
	if body {
		w.mutParams()
	}
	c.walkNodes(root, w.visit)
}

func (w *carrierCheck) visit(n syntax.NodeID) {
	c := w.c
	switch c.t.Kind(n) {
	case syntax.LetStmt:
		w.letBinding(n)
	case syntax.CallExpr, syntax.WsCallExpr:
		w.passedTwice(n)
	}
	if !carrierExprKinds[c.t.Kind(n)] {
		return
	}
	t := c.vars.resolve(c.info.Types[n])
	if !c.r.Types.WrapsBorrow(t) || c.r.hasErrorAt(c.f, n) {
		return
	}
	if what := w.judge(n); what != "" {
		w.report(n, t, what)
	}
}

// Paren, Block, if, if let, match and unsafe only pass a value through; the value's consumer decides.
var carrierExprKinds = map[syntax.NodeKind]bool{
	syntax.Ident: true, syntax.CallExpr: true, syntax.WsCallExpr: true, syntax.BracketExpr: true, syntax.MemberExpr: true,
	syntax.OptMemberExpr: true, syntax.TryExpr: true, syntax.TupleLit: true, syntax.AwaitExpr: true, syntax.Binary: true,
	syntax.MoveExpr: true, syntax.DerefExpr: true,
}

func (w *carrierCheck) judge(n syntax.NodeID) string {
	c := w.c
	if c.t.Kind(n) == syntax.AwaitExpr {
		return "the result of `await`"
	}
	if what := w.captured(n); what != "" {
		return what
	}
	p, ch, ret := w.consumer(n)
	if w.literal(n) {
		if what := w.anchored(n, ret); what != "" {
			return what
		}
	}
	if ret {
		return ""
	}
	return w.consumed(n, p, ch)
}

// consumed judges the node p a carrier value reaches through ch.
func (w *carrierCheck) consumed(n, p, ch syntax.NodeID) string {
	c := w.c
	switch c.t.Kind(p) {
	case syntax.LetStmt:
		s := letStmt(c.t, p)
		if c.t.Kind(s.Pattern) != syntax.PatBind {
			return ""
		}
		if init := c.t.Unparen(s.Init); init == n && !w.literal(n) && !w.callResult(n) {
			return letInitRule
		}
		return ""
	case syntax.MatchExpr, syntax.IfLetExpr, syntax.IsExpr, syntax.TryExpr, syntax.OptMemberExpr, syntax.ExprStmt, syntax.FieldInit, syntax.Lambda:
		return ""
	case syntax.MemberExpr:
		return w.member(n, p)
	case syntax.Binary:
		return w.fallback(p)
	case syntax.CallExpr, syntax.WsCallExpr, syntax.NamedArg:
		if c.t.Kind(p) != syntax.NamedArg && ch == c.t.View(p).AsCallLike().Callee().ID() {
			return "called"
		}
		return w.argument(n, p)
	case syntax.TupleLit:
		if w.literal(n) {
			return ""
		}
		return "put in another `Option`, `Result` or tuple"
	case syntax.AssignStmt:
		target := c.t.View(p).AsAssign().Target().ID()
		if ch == target || c.t.Kind(c.t.Unparen(target)) == syntax.Ident && c.t.View(c.t.Unparen(target)).Tok().Text() == "_" {
			return ""
		}
		return "assigned"
	case syntax.BorrowExpr:
		return "borrowed with `&`"
	}
	return "used here"
}

func (w *carrierCheck) member(n, p syntax.NodeID) string {
	c := w.c
	if call, ok := w.parent[p]; ok && (c.t.Kind(call) == syntax.CallExpr || c.t.Kind(call) == syntax.WsCallExpr) && c.t.View(call).AsCallLike().Callee().ID() == p {
		if fn := c.info.Calls[call].Callee; fn != 0 && c.r.Entities[fn].Kind == EntFn && c.r.Types.BorrowWrapper(c.r.Fn(fn).Owner) {
			return ""
		}
		return "the receiver of a method outside `Option` and `Result`"
	}
	if c.r.Types.IsTupleEnt(c.r.Types.Node(c.vars.resolve(c.info.Types[n])).Ent) {
		return ""
	}
	return "used here"
}

// argument accepts a call argument, the callee's parameter is a place the rules already cover; a wrapper
// literal's argument must itself be a literal.
func (w *carrierCheck) argument(n, p syntax.NodeID) string {
	c := w.c
	call := p
	if c.t.Kind(p) == syntax.NamedArg {
		call = w.parent[w.parent[p]]
	}
	if info := c.info.Calls[call]; info.Kind == CallVariant && c.r.Types.BorrowWrapper(c.r.Entities[info.Callee].Parent) && !w.literal(n) {
		return "put in another `Option`, `Result` or tuple"
	}
	return ""
}
