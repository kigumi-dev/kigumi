package sem

import "kigumi/internal/compiler/syntax"

// dropTemporary records the implicit drop MIR performs when a temporary value
// (or a part of one that no binding takes) reaches the end of its full
// expression. A binding's own drop edge already covers a value it takes, so
// only the parts a pattern leaves behind go through here.
func (c *checker) dropTemporary(n syntax.NodeID, t TypeID) {
	t = c.vars.resolve(t)
	if t == 0 || t == TyPoison {
		return
	}
	// An interface hides its concrete drop, which std relies on treating as
	// unknown rather than impure; a concrete type stays checkable.
	if c.r.Types.Kind(t) == KIface {
		return
	}
	// A closure's Copy-ness isn't settled yet; implicitDrop records it the
	// same way and dropEffect settles it once the closure is known.
	if c.r.Types.Kind(t) != KClosure && c.isCopyType(t) {
		return
	}
	c.edge(EffectEdge{Kind: EdgeDrop, Type: t, Node: n})
}

// dropUnboundPattern emits a drop edge for every value part of a pattern's
// scrutinee that no binding takes: a wildcard, a payload or field the pattern
// omits, or an alternative of a pattern that cannot bind. MIR drops those
// parts with the temporary after the pattern copies out what it binds.
func (c *checker) dropUnboundPattern(p syntax.NodeID, t TypeID) {
	if p == 0 || c.t.Kind(p) == syntax.PatField {
		return
	}
	if info, ok := c.info.Pats[p]; ok && info.Borrow {
		return
	}
	switch c.t.Kind(p) {
	case syntax.PatWildcard, syntax.PatLit, syntax.PatRange, syntax.PatOr:
		// `|` alternatives may not bind, so a match on one leaves the whole
		// scrutinee to the temporary's drop.
		c.dropTemporary(p, t)
	case syntax.PatBind:
		// The binding owns the value; its own scope-exit drop covers it.
	case syntax.PatCtor:
		ent := c.info.Uses[p]
		if ent == 0 {
			return
		}
		if c.r.Entities[ent].Kind != EntVariant {
			// A type test either binds its payload or leaves the existential
			// to drop as a whole.
			if firstBinding(c.t, p) == 0 {
				c.dropTemporary(p, t)
			}
			return
		}
		// A type with its own `drop` runs it on the temporary shell even
		// when the pattern binds every payload.
		if c.customDrop(c.vars.resolve(t)) {
			c.dropTemporary(p, t)
			return
		}
		for s := range c.t.View(p).AsPatCtor().Args().IDs() {
			c.dropUnboundPattern(s, c.info.Types[s])
		}
	case syntax.PatRecord:
		if c.customDrop(c.vars.resolve(t)) {
			c.dropTemporary(p, t)
			return
		}
		c.dropUnboundRecordFields(p, t)
	case syntax.PatTuple:
		for s := range c.t.List(p).IDs() {
			c.dropUnboundPattern(s, c.info.Types[s])
		}
	}
}

// dropUnboundRecordFields handles a record or named-payload variant pattern:
// listed fields recurse, and every field the pattern leaves out drops with the
// temporary record.
func (c *checker) dropUnboundRecordFields(p syntax.NodeID, t TypeID) {
	tt := c.r.Types
	ent := c.info.Uses[p]
	if ent == 0 {
		return
	}
	e := &c.r.Entities[ent]
	rec := c.t.View(p).AsPatRecord()
	used := map[string]bool{}
	for fv := range rec.Fields().Views() {
		f := fv.AsPatField()
		used[f.Name().Text()] = true
		if sub := f.Sub().ID(); sub != 0 {
			c.dropUnboundPattern(sub, c.info.Types[sub])
		}
	}
	n := tt.Node(c.vars.resolve(t))
	subst := func(owner EntityID) map[EntityID]TypeID {
		out := map[EntityID]TypeID{}
		if n.Kind == KNamed {
			for i, prm := range c.r.typeDecl(owner).Params {
				if i < len(n.Args) {
					out[prm] = n.Args[i]
				}
			}
		}
		return out
	}
	switch {
	case e.Kind == EntVariant && e.Flags&EfNamedPayload != 0:
		vi := c.r.variant(ent)
		s := subst(e.Parent)
		for i, name := range vi.Names {
			if !used[name] {
				c.dropTemporary(p, tt.Subst(vi.Payload[i], s))
			}
		}
	case e.Kind == EntType:
		decl := c.r.typeDecl(ent)
		if decl.Form == FormAdt || decl.Form == FormDefined {
			return
		}
		s := subst(ent)
		for _, fld := range decl.Fields {
			if used[c.r.Entities[fld].Name] {
				continue
			}
			c.dropTemporary(p, tt.Subst(c.r.Entities[fld].Type, s))
		}
	}
}

// dropMemberBase accounts for the temporary a field read materializes its
// base in: reading one Copy field from `makePair()` still drops the resource
// fields the read leaves behind, and a non-Copy field read is only consumed
// when it is itself the value, so a sibling resource always drops.
func (c *checker) dropMemberBase(base syntax.NodeID, recv TypeID, fld EntityID, field TypeID) {
	if fld == 0 || c.pathMode(base) != pathTemp {
		return
	}
	if c.isCopyType(field) || c.recordHasOtherResource(recv, fld) {
		c.dropTemporary(base, recv)
	}
}

// recordHasOtherResource: a field read leaves a non-Copy sibling behind, so
// the temporary record drops whatever this read itself takes or copies.
func (c *checker) recordHasOtherResource(recv TypeID, fld EntityID) bool {
	n := c.r.Types.Node(c.vars.resolve(recv))
	if n.Kind != KNamed || c.r.Entities[n.Ent].Kind != EntType {
		return false
	}
	decl := c.r.typeDecl(n.Ent)
	subst := map[EntityID]TypeID{}
	for i, prm := range decl.Params {
		if i < len(n.Args) {
			subst[prm] = n.Args[i]
		}
	}
	for _, f := range decl.Fields {
		if f != fld && !c.isCopyType(c.r.Types.Subst(c.r.Entities[f].Type, subst)) {
			return true
		}
	}
	return false
}
