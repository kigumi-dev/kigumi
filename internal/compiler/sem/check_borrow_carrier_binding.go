package sem

import "kigumi/internal/compiler/syntax"

// letBinding rejects a `let mut` carrier, since a reassignment or a write through `&mut` would swap the borrow it
// holds for one the checker never sees, and a carrier bound to a branching expression, reported once at the init.
func (w *carrierCheck) letBinding(n syntax.NodeID) {
	c := w.c
	s := letStmt(c.t, n)
	ent := c.info.Defs[s.Pattern]
	if c.t.Kind(s.Pattern) != syntax.PatBind || ent == 0 {
		return
	}
	t := c.vars.resolve(c.r.Entities[ent].Type)
	switch init := c.t.Unparen(s.Init); {
	case !c.r.Types.WrapsBorrow(t):
	case s.Flags&syntax.FlagMut != 0:
		w.report(s.Pattern, t, "bound with `let mut`")
	case init != 0 && !carrierExprKinds[c.t.Kind(init)] && !c.r.hasErrorAt(c.f, init):
		w.report(init, t, letInitRule)
	}
}

const letInitRule = "bound by `let` to anything but a call or an `Option`, `Result` or tuple literal"

func (w *carrierCheck) mutParams() {
	c := w.c
	if c.fn == 0 || c.r.Entities[c.fn].Kind != EntFn {
		return
	}
	for _, p := range c.r.Fn(c.fn).Params {
		if e := &c.r.Entities[p]; e.Flags&EfMut != 0 && c.r.Types.WrapsBorrow(e.Type) {
			w.report(e.Node, e.Type, "a `mut` parameter")
		}
	}
}

// passedTwice rejects one `&mut` carrier local handed to two parameters of a call; shared borrows may alias.
func (w *carrierCheck) passedTwice(n syntax.NodeID) {
	c := w.c
	seen := map[EntityID]bool{}
	for a := range c.t.View(n).AsCallLike().Args().Views() {
		v := c.t.Unparen(a.ArgValue().ID())
		if c.t.Kind(v) != syntax.Ident || !c.r.LendsMut(c.vars.resolve(c.info.Types[v])) || !c.r.Types.WrapsBorrow(c.vars.resolve(c.info.Types[v])) {
			continue
		}
		ent := c.info.Uses[v]
		if seen[ent] && !c.r.hasErrorAt(c.f, v) {
			w.report(v, c.vars.resolve(c.info.Types[v]), "passed twice to one call")
		}
		seen[ent] = true
	}
}
