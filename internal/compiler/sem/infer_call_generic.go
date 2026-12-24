package sem

import "kigumi/internal/compiler/syntax"

// Brackets are ambiguous: `obj.items[0](x)` indexes a field then calls the
// element; otherwise they're a method's explicit type arguments.
func (c *checker) callBracketMethod(n, callee syntax.NodeID, args []syntax.NodeID, want TypeID) (TypeID, bool) {
	br := c.t.View(callee).AsBracket()
	inner := br.Base().ID()
	if c.t.Kind(inner) != syntax.MemberExpr || c.resolveHead(inner).kind != headValue {
		return 0, false
	}
	tt := c.r.Types
	member := c.t.View(inner).AsMember()
	base := member.Base().ID()
	name := member.Member().Text()
	items := br.Args().AppendIDs(nil)
	recv := c.vars.resolve(c.synth(base))
	if recv == TyPoison {
		c.synthArgs(args)
		return TyPoison, true
	}
	if !c.replaying && c.receiverOpen(recv) {
		return c.deferBracketMethod(n, callee, args, want), true
	}
	recv, valueType, ok := c.settleReceiver(base, recv, name, nil)
	if !ok {
		c.synthArgs(args)
		return TyPoison, true
	}
	if !c.replaying && c.receiverOpen(valueType) {
		return c.deferBracketMethod(n, callee, args, want), true
	}
	owner := EntityID(0)
	if tt.Kind(valueType) == KNamed {
		owner = tt.Node(valueType).Ent
	}
	match := c.r.memberField(owner, name)
	if c.reportNumericMember(inner, valueType, match) {
		c.synthArgs(args)
		return TyPoison, true
	}
	isField := match.field != 0
	if isField || c.memberSetHere(valueType, name) == 0 && !c.hasRequirement(valueType, name) {
		ft := c.vars.resolve(c.memberOn(inner, base, recv, name))
		c.setType(inner, ft)
		if ft == TyPoison {
			c.synthArgs(args)
			return TyPoison, true
		}
		if len(items) != 1 {
			c.errAt(callee, cIndexCount)
			c.synthArgs(args)
			return TyPoison, true
		}
		index := c.vars.resolve(c.synth(items[0]))
		elem := c.indexType(callee, items[0], ft, index)
		c.setType(callee, elem)
		return c.callValue(n, 0, c.vars.resolve(elem), args, want), true
	}
	var params []EntityID
	if set := c.r.memberSet(valueType, name); set != 0 {
		if members := c.visibleMembersFor(valueType, set); len(members) == 1 {
			params = c.ownGenerics(members[0])
		}
	}
	if len(params) == 0 {
		if req := c.requirementFor(valueType, name); req != 0 {
			params = c.ownGenerics(req)
		}
	}
	var typeArgs []TypeID
	for i, a := range items {
		typeArgs = append(typeArgs, c.r.resolveExprGenericArg(c.f, c.scope, a, entAt(params, i)))
	}
	return c.callMethodOn(n, inner, base, recv, valueType, typeArgs, args, want), true
}

// settleReceiver fixes the type of a still-untyped literal receiver by the method it names.
func (c *checker) settleReceiver(base syntax.NodeID, recv TypeID, name string, args []syntax.NodeID) (TypeID, TypeID, bool) {
	tt := c.r.Types
	if c.vars.pendingLiteral(recv) {
		recv = c.vars.settleLiterals(recv)
	}
	valueType := recv
	if tt.Kind(recv) == KRef {
		valueType = tt.Node(recv).Elem
	}
	if c.vars.pendingIntLocal(valueType) || c.vars.openKeep(valueType) {
		return recv, valueType, true
	}
	recv, valueType = c.settlePendingReceiver(recv, valueType, name, args)
	if tt.Kind(valueType) == KUntyped {
		if lit := c.literalNode(base); c.isConstLiteral(lit) {
			resolved, ok := c.resolveLiteralReceiver(valueType, name)
			if hinted, hok := c.selfArgReceiver(valueType, name, args); hok {
				resolved, ok = hinted, true
			}
			if ok {
				if recv = c.adopt(lit, resolved); recv == TyPoison {
					return recv, valueType, false
				}
				valueType = recv
			}
		}
	}
	return recv, valueType, true
}

// receiverOpen reports whether a method receiver is an unresolved inferred integer local (possibly behind &).
func (c *checker) receiverOpen(t TypeID) bool {
	t = c.vars.resolve(t)
	if c.vars.openKeep(t) {
		return true
	}
	if n := c.r.Types.Node(t); n.Kind == KRef {
		return c.vars.openKeep(c.vars.resolve(n.Elem))
	}
	return false
}

// selfArgReceiver types an untyped integer literal receiver as the integer type of a plain first argument when that
// type has the method with a first parameter of its own type, as in `(0).wrappingSub(x)`.
func (c *checker) selfArgReceiver(untyped TypeID, name string, args []syntax.NodeID) (TypeID, bool) {
	if untyped != TyUntypedInt || len(args) == 0 {
		return 0, false
	}
	switch c.t.Kind(args[0]) {
	case syntax.Ident, syntax.MemberExpr:
	default:
		return 0, false
	}
	t := c.vars.resolve(c.synth(args[0]))
	if !c.r.Types.IsInteger(t) {
		return 0, false
	}
	set := c.memberSetHere(t, name)
	if set == 0 {
		return 0, false
	}
	for _, m := range c.visibleMembersFor(t, set) {
		ps := c.r.Fn(m).Params
		if len(ps) == 0 || c.r.Entities[ps[0]].Type != t {
			return 0, false
		}
	}
	return t, true
}
