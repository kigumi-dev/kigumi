package sem

import (
	"slices"

	"kigumi/internal/compiler/syntax"
)

// synthFallback implements `a || b`.
func (c *checker) synthFallback(n, lhs, rhs syntax.NodeID, want TypeID) TypeID {
	tt := c.r.Types
	l := c.vars.resolve(c.synth(lhs))
	if tt.Kind(l) == KUntyped {
		l = c.adopt(c.literalNode(lhs), defaultOf(l))
	}
	if l == TyPoison {
		c.fallbackPoison(rhs)
		return TyPoison
	}
	if !c.replaying && c.vars.containsOpenKeep(l) {
		return c.deferFallback(n, lhs, rhs, want)
	}
	v, r, witness, ok := c.fallbackParts(n, lhs, l)
	if !ok {
		c.fallbackPoison(rhs)
		return TyPoison
	}
	c.info.Calls[n] = CallInfo{Kind: CallFallback, Callee: witness}
	c.reservePayloadTake(lhs, l, v)
	// On the miss path MIR extracts the failure payload and drops it when no
	// arm parameter binds it; the hit payload moves out to the result.
	if r != 0 && r != TyUnit && c.t.Kind(rhs) != syntax.Lambda {
		c.dropTemporary(lhs, r)
	}
	c.touched = append(c.touched, n)
	result := v
	if want != 0 {
		steps, ok := c.coerceSteps(lhs, v, want)
		if !ok || slices.ContainsFunc(steps, func(s CoStep) bool { return s.Kind == CoCopyOut }) {
			c.mismatch(n, want, v)
			return TyPoison
		}
		if len(steps) > 0 {
			c.info.Coerce[n] = Coercion{From: v, Steps: steps}
			c.chargeCoercion(n, c.info.Coerce[n])
			call := c.info.Calls[n]
			call.HitLift = true
			c.info.Calls[n] = call
		}
		result = want
	}
	c.branch++
	rhsDead := false
	if v, ok := c.knownBool(lhs); ok && v && c.vars.resolve(l) == TyBool {
		rhsDead = true
		c.dead++
	}
	if c.t.Kind(rhs) == syntax.Lambda {
		c.fallbackArm(rhs, r, result)
	} else {
		c.check(rhs, result)
		c.consumeWhole(rhs)
	}
	if rhsDead {
		c.dead--
	}
	c.branch--
	return result
}

func (c *checker) fallbackPoison(rhs syntax.NodeID) {
	if c.t.Kind(rhs) != syntax.Lambda {
		c.branch++
		c.synth(rhs)
		c.branch--
	}
}

func (c *checker) fallbackParts(n, lhs syntax.NodeID, l TypeID) (v, r TypeID, witness EntityID, ok bool) {
	tt := c.r.Types
	if l == TyBool {
		return TyBool, TyUnit, 0, true
	}
	if elem, isOpt := tt.IsOption(l); isOpt {
		if elem == TyBool {
			c.errAt(n, cFallbackOptionBool)
		}
		return elem, TyUnit, 0, true
	}
	if val, e, isRes := tt.IsResult(l); isRes {
		return val, e, 0, true
	}
	if set := c.memberSetHere(l, "branch"); set != 0 {
		branch := c.r.langItem(c.f, n, "Branch")
		var methods []EntityID
		for _, m := range c.visibleMembersFor(l, set) {
			if c.r.Entities[m].Kind == EntFn {
				methods = append(methods, m)
			}
		}
		if len(methods) == 0 {
			c.errAt(lhs, cFallbackNotSupported, l)
			return 0, 0, 0, false
		}
		if len(methods) > 1 {
			c.errAt(lhs, cFallbackBranchAmbiguous, l)
			return 0, 0, 0, false
		}
		m := methods[0]
		info := c.r.Fn(m)
		s := tt.Node(info.Sig)
		switch {
		case len(s.Args) != 0 || s.Flags&(fnVariadic|fnCVariadic) != 0:
			c.errAt(lhs, cFallbackBranchArity)
			return 0, 0, 0, false
		case info.Recv != RecvMove:
			c.errAt(lhs, cFallbackBranchReceiver)
			return 0, 0, 0, false
		case info.Declared&EffAsync != 0:
			c.errAt(lhs, cFallbackBranchAsync)
			return 0, 0, 0, false
		case len(info.Witnesses) > 0 || len(info.ConstParams) > 0:
			c.errAt(lhs, cFallbackBranchHidden)
			return 0, 0, 0, false
		}
		sig, _, bad := c.instantiateFn(n, m, nil, l)
		if bad {
			return 0, 0, 0, false
		}
		ret := c.vars.resolve(tt.Node(sig).Elem)
		var v, r TypeID
		ok := false
		if tt.Kind(ret) == KNamed {
			if tt.Node(ret).Ent == branch {
				v, r, ok = tt.Node(ret).Args[0], tt.Node(ret).Args[1], true
			} else if elem, isOpt := tt.IsOption(ret); isOpt {
				v, r, ok = elem, TyUnit, true
			}
		}
		if !ok {
			c.errAt(lhs, cFallbackBranchResult, ret)
			return 0, 0, 0, false
		}
		c.r.useEntity(c.f, lhs, m)
		c.checkReceiver(lhs, l, m, nil)
		c.edge(EffectEdge{Kind: EdgeCall, Target: m, Node: n})
		return v, r, m, true
	}
	c.errAt(lhs, cFallbackNotSupported, l)
	return 0, 0, 0, false
}

func (c *checker) fallbackArm(lambda syntax.NodeID, r, want TypeID) {
	lam := c.t.View(lambda).AsLambda()
	params := lam.Params()
	body := lam.Body().ID()
	if params.Len() != 1 {
		c.errAt(lambda, cFallbackArmArity)
		c.setType(lambda, TyPoison)
		return
	}
	p := params.ItemID(0)
	ps := param(c.t, p)
	if ps.Type != 0 {
		annotated := c.resolveLocalType(ps.Type)
		if annotated != r && annotated != TyPoison {
			c.errAt(ps.Type, cFallbackArmParamType, r, annotated)
		}
	}
	saved := c.scope
	c.pushScope(ScopeArm, lambda)
	c.r.Scopes[c.scope].Params = true
	c.declareLocal(p, c.t.View(p).Tok().Text(), r, false)
	c.setType(p, r)
	c.check(body, want)
	c.consumeWhole(body)
	c.popScope(saved)
	c.setType(lambda, want)
}

func (c *checker) reservePayloadTake(operand syntax.NodeID, whole, payload TypeID) {
	if whole == TyBool || c.r.Types.Kind(whole) == KRef || !c.ownsType(payload) || c.rejectPayloadTake(operand, whole) {
		return
	}
	c.reserveUse(operand)
}
