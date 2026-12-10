package sem

import "kigumi/internal/compiler/syntax"

// anchored checks what a literal is built from: each borrow straight from an owned local or a parameter, or a
// returned value the borrow checker traces to a parameter; a `for` element binding is never accepted.
func (w *carrierCheck) anchored(n syntax.NodeID, ret bool) string {
	c := w.c
	for i, a := range w.literalArgs(n) {
		if w.literal(a) {
			continue
		}
		ent, _ := c.identPlaceEnt(a)
		at := c.vars.resolve(c.info.Types[a])
		if c.t.Kind(a) == syntax.Ident && w.forBinding(ent) && (c.r.Types.CarriesBorrow(at) || w.expectsBorrow(n, i)) {
			return forElementWhat + "`" + c.t.View(a).Tok().Text() + "`"
		}
		if !c.r.Types.CarriesBorrow(at) {
			continue
		}
		if !ret && !w.ownedSource(a) {
			return "built from a borrow that is not taken from an owned local or a parameter"
		}
	}
	return ""
}

// expectsBorrow reports that the literal n takes its i-th argument as a borrow, so a plain value there is the
// element read as a borrow.
func (w *carrierCheck) expectsBorrow(n syntax.NodeID, i int) bool {
	c := w.c
	node := c.r.Types.Node(c.vars.resolve(c.info.Types[c.t.Unparen(n)]))
	if c.t.Kind(c.t.Unparen(n)) == syntax.TupleLit {
		return i < len(node.Args) && c.r.Types.CarriesBorrow(node.Args[i])
	}
	for _, a := range node.Args {
		if c.r.Types.CarriesBorrow(a) {
			return true
		}
	}
	return false
}

func (w *carrierCheck) literalArgs(n syntax.NodeID) []syntax.NodeID {
	c := w.c
	n = c.t.Unparen(n)
	var out []syntax.NodeID
	if c.t.Kind(n) == syntax.TupleLit {
		for it := range c.t.List(n).IDs() {
			out = append(out, c.t.Unparen(it))
		}
		return out
	}
	if c.t.Kind(n) != syntax.CallExpr && c.t.Kind(n) != syntax.WsCallExpr {
		return nil
	}
	for a := range c.t.View(n).AsCallLike().Args().Views() {
		out = append(out, c.t.Unparen(a.ArgValue().ID()))
	}
	return out
}

// ownedSource is `&place` of an owned local or a parameter, a borrow parameter, a local bound once to such a
// `&place`, or a call whose borrowing arguments are all such sources.
func (w *carrierCheck) ownedSource(a syntax.NodeID) bool {
	c := w.c
	if w.callResult(a) {
		return w.callSources(a)
	}
	switch c.t.Kind(a) {
	case syntax.BorrowExpr:
		root := c.rootOf(c.t.View(a).AsBorrow().Operand().ID())
		if root == 0 {
			return false
		}
		e := &c.r.Entities[root]
		return e.Kind == EntParam || e.Kind == EntLocal && !c.r.Types.CarriesBorrow(c.vars.resolve(e.Type))
	case syntax.Ident:
		ent := c.info.Uses[a]
		if ent == 0 {
			return false
		}
		if c.r.Entities[ent].Kind == EntParam || c.r.Entities[ent].Kind == EntLocal && !c.r.Types.CarriesBorrow(c.vars.resolve(c.r.Entities[ent].Type)) {
			return true
		}
		if init, ok := c.letInit[ent]; ok {
			return w.literal(init) && w.literalSources(init) || w.ownedSource(c.t.Unparen(init))
		}
		if scrut, ok := w.patternSource(ent); ok {
			return w.ownedSource(scrut)
		}
	}
	return false
}

func (w *carrierCheck) literalSources(n syntax.NodeID) bool {
	for _, a := range w.literalArgs(n) {
		if w.c.r.Types.CarriesBorrow(w.c.vars.resolve(w.c.info.Types[a])) && !w.literal(a) && !w.ownedSource(a) {
			return false
		}
	}
	return true
}

// patternSource is the value a binding of `let`, `match`, `if let` or `is` destructures; a `for` binding has none.
func (w *carrierCheck) patternSource(ent EntityID) (syntax.NodeID, bool) {
	c := w.c
	if c.r.Entities[ent].Kind != EntLocal || c.r.Entities[ent].File != c.f {
		return 0, false
	}
	for n, ok := c.r.Entities[ent].Node, true; ok; n, ok = w.parent[n] {
		switch c.t.Kind(n) {
		case syntax.PatBind, syntax.PatTuple, syntax.PatCtor, syntax.PatRecord, syntax.PatField, syntax.PatOr, syntax.List:
			continue
		case syntax.LetStmt:
			return c.t.Unparen(letStmt(c.t, n).Init), true
		case syntax.MatchArm:
			m, _ := w.up(n)
			return c.t.Unparen(c.t.View(m).AsMatch().Scrutinee().ID()), c.t.Kind(m) == syntax.MatchExpr
		case syntax.IfLetExpr:
			return c.t.Unparen(ifLet(c.t, n).Init), true
		case syntax.IsExpr:
			return c.t.Unparen(c.t.View(n).AsIs().Left().ID()), true
		}
		return 0, false
	}
	return 0, false
}

// forBinding reports a local a `for` pattern binds.
func (w *carrierCheck) forBinding(ent EntityID) bool {
	c := w.c
	if ent == 0 || c.r.Entities[ent].Kind != EntLocal || c.r.Entities[ent].File != c.f {
		return false
	}
	for n, ok := c.r.Entities[ent].Node, true; ok; n, ok = w.parent[n] {
		if c.t.Kind(n) == syntax.ForExpr {
			return true
		}
		switch c.t.Kind(n) {
		case syntax.PatBind, syntax.PatTuple, syntax.PatCtor, syntax.PatRecord, syntax.PatField, syntax.PatOr, syntax.List:
		default:
			return false
		}
	}
	return false
}

// captured reports a carrier local of an enclosing scope read inside a closure.
func (w *carrierCheck) captured(n syntax.NodeID) string {
	c := w.c
	if c.t.Kind(n) != syntax.Ident {
		return ""
	}
	ent := c.info.Uses[n]
	if ent == 0 || (c.r.Entities[ent].Kind != EntLocal && c.r.Entities[ent].Kind != EntParam) {
		return ""
	}
	decl := c.r.Entities[ent].Node
	for p, ok := w.parent[n]; ok; p, ok = w.parent[p] {
		if c.t.Kind(p) == syntax.Lambda {
			if !w.within(decl, p) {
				return "captured by a closure"
			}
			return ""
		}
	}
	return ""
}

func (w *carrierCheck) within(n, outer syntax.NodeID) bool {
	for p := n; p != 0; {
		if p == outer {
			return true
		}
		next, ok := w.parent[p]
		if !ok {
			return false
		}
		p = next
	}
	return false
}

func (w *carrierCheck) callSources(n syntax.NodeID) bool {
	c := w.c
	call := c.t.View(n).AsCallLike()
	parts := []syntax.NodeID{}
	if callee := call.Callee(); callee.Kind() == syntax.MemberExpr && c.info.Calls[n].Kind == CallMethod {
		parts = append(parts, callee.AsMember().Base().ID())
	}
	for a := range call.Args().Views() {
		parts = append(parts, a.ArgValue().ID())
	}
	found := false
	for _, a := range parts {
		a = c.t.Unparen(a)
		if !c.r.Types.CarriesBorrow(c.vars.resolve(c.info.Types[a])) && c.t.Kind(a) != syntax.BorrowExpr {
			continue
		}
		if !w.ownedSource(a) {
			return false
		}
		found = true
	}
	return found
}
