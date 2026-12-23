package sem

import "kigumi/internal/compiler/syntax"

// Whether the plan holds it by address is left to the built program, like a lend.
func (c *checker) addrChain(n syntax.NodeID) bool {
	for i := 0; n != 0 && i < 64; i++ {
		n = c.t.Unparen(n)
		if t := c.vars.resolve(c.info.Types[n]); !c.r.AddrAgg(c.refTarget(t)) {
			return false
		}
		switch c.t.Kind(n) {
		case syntax.MemberExpr:
			n = c.t.View(n).AsMember().Base().ID()
		case syntax.BracketExpr:
			n = c.t.View(n).Base().ID()
		case syntax.Ident:
			ent := c.info.Uses[n]
			if ent == 0 {
				return false
			}
			return c.addrRoot(ent)
		default:
			return false
		}
	}
	return false
}

func (c *checker) refTarget(t TypeID) TypeID {
	if c.r.Types.Kind(t) == KRef {
		return c.r.Types.Node(t).Elem
	}
	return t
}

func (c *checker) addrStore(lhs syntax.NodeID) bool {
	switch c.t.Kind(c.t.Unparen(lhs)) {
	case syntax.MemberExpr:
		return c.addrChain(c.t.View(c.t.Unparen(lhs)).AsMember().Base().ID())
	case syntax.BracketExpr:
		return c.addrChain(c.t.View(c.t.Unparen(lhs)).Base().ID())
	}
	return false
}

// addrRoot excludes what the built program keeps boxed whatever its type: a captured local, a closure's parameter, an
// async body's names, a parameter its function takes another way.
func (c *checker) addrRoot(ent EntityID) bool {
	e := &c.r.Entities[ent]
	if e.Flags&(EfCapturedMut|EfAddrTaken) != 0 {
		return false
	}
	if c.fn != 0 && c.r.Entities[c.fn].Kind == EntFn && c.r.Fn(c.fn).Declared&EffAsync != 0 {
		return false
	}
	switch e.Kind {
	case EntLocal:
		return true
	case EntParam:
		owner := e.Parent
		if c.r.Entities[owner].Kind != EntFn {
			return false
		}
		if c.r.Types.Kind(c.vars.resolve(e.Type)) == KRef || c.r.IsMutSelf(ent) {
			return c.r.DirectRefParamSlot(owner, ent)
		}
		return c.r.DirectParamSlot(owner, ent)
	}
	return false
}
