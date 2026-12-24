package sem

import (
	"slices"

	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/token"
)

// newIntLocal creates the single type variable an unannotated integer-literal local infers from its uses.
func (c *checker) newIntLocal(n syntax.NodeID, name string, init syntax.NodeID) TypeID {
	v := c.vars.fresh(n, name)
	i, _ := c.vars.index(v)
	c.vars.pending[i] = 1
	c.vars.keepOpen[i] = true
	c.vars.intLocal[i] = true
	c.vars.intDepth[i] = c.localDepth
	c.vars.localInit[i] = init
	return v
}

// intLocalsAsInt replaces still-open inferred integer locals with Int in a type shape used only for property queries.
func (c *checker) intLocalsAsInt(t TypeID) TypeID {
	t = c.vars.resolve(t)
	if t == 0 || !c.r.Types.ContainsVar(t) {
		return t
	}
	tt := c.r.Types
	n := tt.Node(t)
	if n.Kind == KVar {
		if c.vars.pendingIntLocal(t) {
			return TyI64
		}
		return t
	}
	elem := c.intLocalsAsInt(n.Elem)
	life := c.intLocalsAsInt(n.Lifetime)
	args := make([]TypeID, len(n.Args))
	changed := elem != n.Elem || life != n.Lifetime
	for i, a := range n.Args {
		args[i] = c.intLocalsAsInt(a)
		changed = changed || args[i] != a
	}
	if !changed {
		return t
	}
	return tt.Intern(tt.absorbEscMarks(typeNode{Kind: n.Kind, Flags: n.Flags, Ent: n.Ent, Elem: elem, Lifetime: life, Var: n.Var, Args: args}))
}

// isCopyType is isCopy while inferred integer locals are still open; every integer type is Copy.
func (c *checker) isCopyType(t TypeID) bool {
	t = c.vars.resolve(t)
	if c.vars.pendingIntLocal(t) {
		return true
	}
	if c.r.Types.ContainsVar(t) {
		if sub := c.intLocalsAsInt(t); sub != t {
			return c.r.isCopy(sub)
		}
	}
	return c.r.isCopy(t)
}

// scalarRefElem is ScalarRefElem while a `&mut T` referent may still be an inferred integer local.
func (c *checker) scalarRefElem(t TypeID) (TypeID, bool) {
	t = c.vars.resolve(t)
	if elem, ok := c.r.ScalarRefElem(t); ok {
		return elem, true
	}
	n := c.r.Types.Node(t)
	if n.Kind == KRef && n.Flags&flagMut != 0 && c.vars.pendingIntLocal(n.Elem) {
		return n.Elem, true
	}
	return 0, false
}

// wholeRefBinding is Result.wholeRefBinding while an inferred integer local still settles its scalar shape.
func (c *checker) wholeRefBinding(t TypeID) bool {
	if _, scalar := c.scalarRefElem(t); scalar {
		return false
	}
	_, ok := c.r.MutRefElem(c.vars.resolve(t))
	return ok
}

// effectEdgeSlices resolves the types in a slice of effect edges.
func (c *checker) resolveEdgeSlice(edges []EffectEdge) {
	for i := range edges {
		edges[i].Type = c.vars.resolve(edges[i].Type)
		edges[i].From = c.vars.resolve(edges[i].From)
	}
}

func (c *checker) resolveClosureEdges(ids []EntityID) {
	for _, id := range ids {
		c.resolveEdgeSlice(c.r.closure(id).Edges)
	}
}

func (c *checker) nodeHasOpenKeep(n syntax.NodeID) bool {
	v := c.vars
	if v.containsOpenKeep(c.info.Types[n]) {
		return true
	}
	if def := c.info.Defs[n]; def != 0 && v.containsOpenKeep(c.r.Entities[def].Type) {
		return true
	}
	if p, ok := c.info.Pats[n]; ok && v.containsOpenKeep(p.Type) {
		return true
	}
	if co, ok := c.info.Coerce[n]; ok {
		if v.containsOpenKeep(co.From) {
			return true
		}
		for _, s := range co.Steps {
			if v.containsOpenKeep(s.To) {
				return true
			}
		}
	}
	if inst, ok := c.info.ItemInst[n]; ok {
		for _, t := range inst {
			if v.containsOpenKeep(t) {
				return true
			}
		}
	}
	if call, ok := c.info.Calls[n]; ok {
		if v.containsOpenKeep(call.Box) || v.containsOpenKeep(call.IterType) {
			return true
		}
		for _, t := range call.Inst {
			if v.containsOpenKeep(t) {
				return true
			}
		}
		for _, a := range call.ConstArgs {
			if v.containsOpenKeep(a.Type) {
				return true
			}
		}
	}
	if oc, ok := c.info.OptChains[n]; ok && v.containsOpenKeep(oc.Elem) {
		return true
	}
	if asm, ok := c.info.Asm[n]; ok && asm != nil && v.containsOpenKeep(asm.Result) {
		return true
	}
	return false
}

func (c *checker) deferTouchedNode(n syntax.NodeID) {
	if c.intPendingSet == nil {
		c.intPendingSet = map[syntax.NodeID]bool{}
	}
	if c.intPendingSet[n] {
		return
	}
	c.intPendingSet[n] = true
	c.intPendingNodes = append(c.intPendingNodes, n)
}

type deferredUnaryCheck struct {
	node syntax.NodeID
	op   token.Kind
	typ  TypeID
}

type deferredShiftCheck struct {
	rhs syntax.NodeID
	typ TypeID
}

// deferredKind identifies which resolution pass a deferred action replays.
type deferredKind uint8

const (
	defFreeOverload deferredKind = iota + 1
	defMethodCall
	defMethodOn
	defMember
	defBracketMethod
	defFallback
)

type deferredAction struct {
	kind     deferredKind
	node     syntax.NodeID
	callee   syntax.NodeID
	base     syntax.NodeID
	lhs      syntax.NodeID
	rhs      syntax.NodeID
	set      OverloadSetID
	typeArgs []TypeID
	args     []syntax.NodeID
	want     TypeID
	result   TypeID
	piped    syntax.NodeID
}

func (c *checker) newDeferredResult(n syntax.NodeID) TypeID {
	v := c.vars.fresh(n, "result")
	i, _ := c.vars.index(v)
	c.vars.keepOpen[i] = true
	return v
}

func (c *checker) deferAction(a *deferredAction) TypeID {
	a.result = c.newDeferredResult(a.node)
	if c.deferredAt == nil {
		c.deferredAt = map[syntax.NodeID]*deferredAction{}
	}
	c.deferredAt[a.node] = a
	c.deferredActions = append(c.deferredActions, a)
	return a.result
}

func (c *checker) deferredForNode(n syntax.NodeID) *deferredAction {
	if c.deferredAt == nil {
		return nil
	}
	return c.deferredAt[n]
}

func (c *checker) noteDeferredWant(n syntax.NodeID, want TypeID) bool {
	a := c.deferredForNode(n)
	if a == nil {
		return false
	}
	if want != 0 {
		a.want = want
	}
	return true
}

// overloadNeedsDefer reports whether overload selection depends on a still-open inferred integer local.
func (c *checker) overloadNeedsDefer(args []syntax.NodeID, recv TypeID) bool {
	if c.vars.containsOpenKeep(recv) {
		return true
	}
	for _, a := range args {
		if a == 0 {
			continue
		}
		value := a
		if c.t.Kind(value) == syntax.NamedArg {
			value = c.t.View(value).AsNamedArg().Value().ID()
		} else if c.t.Kind(value) == syntax.Spread {
			value = c.t.View(value).AsSpread().Value().ID()
		}
		if c.t.Kind(value) == syntax.Lambda {
			continue
		}
		if _, ok := c.literalTree(value); ok {
			continue
		}
		if c.vars.containsOpenKeep(c.synth(value)) {
			return true
		}
	}
	return false
}

// deferFreeOverload records an overload call whose argument types are not settled yet.
func (c *checker) deferFreeOverload(n, callee syntax.NodeID, set OverloadSetID, typeArgs []TypeID, args []syntax.NodeID, want TypeID) TypeID {
	if a := c.deferredForNode(n); a != nil {
		if want != 0 {
			a.want = want
		}
		return a.result
	}
	c.synthArgs(args)
	return c.deferAction(&deferredAction{kind: defFreeOverload, node: n, callee: callee, set: set,
		typeArgs: slices.Clone(typeArgs), args: slices.Clone(args), want: want, piped: c.piped[n]})
}

// deferMethodCall records a method call whose receiver or overloaded arguments are open.
func (c *checker) deferMethodCall(n, callee syntax.NodeID, args []syntax.NodeID, want TypeID) TypeID {
	if a := c.deferredForNode(n); a != nil {
		if want != 0 {
			a.want = want
		}
		return a.result
	}
	c.synthArgs(args)
	return c.deferAction(&deferredAction{kind: defMethodCall, node: n, callee: callee,
		args: slices.Clone(args), want: want, piped: c.piped[n]})
}

// deferMethodOn records a method-overload call after receiver resolution, preserving explicit type arguments.
func (c *checker) deferMethodOn(n, callee, base syntax.NodeID, typeArgs []TypeID, args []syntax.NodeID, want TypeID) TypeID {
	if a := c.deferredForNode(n); a != nil {
		if want != 0 {
			a.want = want
		}
		return a.result
	}
	c.synthArgs(args)
	return c.deferAction(&deferredAction{kind: defMethodOn, node: n, callee: callee, base: base,
		typeArgs: slices.Clone(typeArgs), args: slices.Clone(args), want: want, piped: c.piped[n]})
}

// deferMember records a non-call member lookup on an unresolved receiver.
func (c *checker) deferMember(n syntax.NodeID, want TypeID) TypeID {
	if a := c.deferredForNode(n); a != nil {
		if want != 0 {
			a.want = want
		}
		return a.result
	}
	return c.deferAction(&deferredAction{kind: defMember, node: n, want: want})
}

// deferBracketMethod records a method call with explicit type arguments on an unresolved receiver.
func (c *checker) deferBracketMethod(n, callee syntax.NodeID, args []syntax.NodeID, want TypeID) TypeID {
	if a := c.deferredForNode(n); a != nil {
		if want != 0 {
			a.want = want
		}
		return a.result
	}
	c.synthArgs(args)
	return c.deferAction(&deferredAction{kind: defBracketMethod, node: n, callee: callee,
		args: slices.Clone(args), want: want, piped: c.piped[n]})
}

// deferFallback records a fallback whose left side still has an open inferred type.
func (c *checker) deferFallback(n, lhs, rhs syntax.NodeID, want TypeID) TypeID {
	if a := c.deferredForNode(n); a != nil {
		if want != 0 {
			a.want = want
		}
		return a.result
	}
	if c.t.Kind(rhs) != syntax.Lambda {
		c.synth(rhs)
	}
	return c.deferAction(&deferredAction{kind: defFallback, node: n, lhs: lhs, rhs: rhs, want: want})
}

func (c *checker) finishDeferredResult(a *deferredAction, ret TypeID) {
	if ret == TyPoison || ret == 0 {
		c.vars.poison(a.result)
		return
	}
	if !c.vars.unify(a.result, ret) {
		c.mismatch(a.node, c.vars.resolve(a.result), ret)
		c.vars.poison(a.result)
		return
	}
	if a.piped != 0 {
		ci := c.info.Calls[a.node]
		ci.Piped = a.piped
		c.info.Calls[a.node] = ci
	}
	if a.want != 0 {
		c.coerce(a.node, c.vars.resolve(ret), a.want)
	}
}

func (c *checker) replayDeferredActions() {
	if len(c.deferredActions) == 0 {
		return
	}
	c.replaying = true
	for i := 0; i < len(c.deferredActions); i++ {
		a := c.deferredActions[i]
		var ret TypeID
		switch a.kind {
		case defFreeOverload:
			m, deferred := c.pickOverloadOrDefer(a.node, a.set, a.args, 0, a.want, false)
			if deferred || m == 0 {
				c.vars.poison(a.result)
				continue
			}
			c.info.Uses[a.callee] = m
			ret = c.callFn(a.node, m, a.typeArgs, a.args, a.want, 0, 0)
		case defMethodCall:
			ret = c.callMethod(a.node, a.callee, a.args, a.want)
		case defMethodOn:
			member := c.t.View(a.callee).AsMember()
			base := a.base
			if base == 0 {
				base = member.Base().ID()
			}
			recv := c.vars.resolve(c.synthPlace(base))
			if recv == TyPoison {
				c.vars.poison(a.result)
				continue
			}
			recv, valueType, ok := c.settleReceiver(base, recv, member.Member().Text(), a.args)
			if !ok {
				c.vars.poison(a.result)
				continue
			}
			ret = c.callMethodOn(a.node, a.callee, base, recv, valueType, a.typeArgs, a.args, a.want)
		case defMember:
			ret = c.synthMember(a.node)
		case defBracketMethod:
			var ok bool
			ret, ok = c.callBracketMethod(a.node, a.callee, a.args, a.want)
			if !ok {
				ret = TyPoison
			}
		case defFallback:
			ret = c.synthFallback(a.node, a.lhs, a.rhs, a.want)
		}
		c.finishDeferredResult(a, ret)
	}
	c.replaying = false
}

func (c *checker) resolveDeferredUnary() {
	tt := c.r.Types
	for _, u := range c.deferredUnary {
		t := c.vars.resolve(u.typ)
		if u.op != token.Minus || !tt.IsInteger(t) {
			continue
		}
		if tt.IsSigned(t) {
			c.edge(EffectEdge{Kind: EdgePanic, Node: u.node})
		} else {
			c.errAt(u.node, cUnaryMinusUnsigned, t)
		}
	}
	for _, s := range c.deferredShifts {
		c.checkConstCount(s.rhs, c.vars.resolve(s.typ))
	}
}

func (c *checker) closeKeepVars() {
	v := c.vars
	for {
		changed := false
		for i := 0; i < len(v.binding); i++ {
			if !v.keepOpen[i] || v.binding[i] != 0 {
				continue
			}
			switch {
			case v.intLocal[i]:
				v.setBinding(uint32(i), TyI64)
			case v.letOpen[i]:
				switch {
				case v.pending[i] == 1:
					v.setBinding(uint32(i), TyI64)
				case v.pending[i] == 2:
					v.setBinding(uint32(i), TyF64)
				case v.lifetimeDefault[i] != 0:
					v.setBinding(uint32(i), v.lifetimeDefault[i])
				case v.emptyArrays[uint32(i)]:
					c.errAt(v.origin[i], cArrayEmptyNoTyp)
					v.setBinding(uint32(i), TyPoison)
				default:
					c.reportUnresolvedVar(uint32(i))
					v.setBinding(uint32(i), TyPoison)
				}
			default:
				v.setBinding(uint32(i), TyPoison)
			}
			changed = true
		}
		if !changed {
			return
		}
	}
}

func (c *checker) injectPendingNodes() {
	seen := map[syntax.NodeID]bool{}
	for _, n := range c.touched[c.touchedBase:] {
		seen[n] = true
	}
	for _, n := range c.intPendingNodes {
		if seen[n] {
			continue
		}
		seen[n] = true
		c.touched = append(c.touched, n)
	}
	c.intPendingNodes = nil
	c.intPendingSet = nil
}

func (c *checker) resolveBodyStructures() {
	c.resolveClosures(c.allClosures)
	c.resolveClosureEdges(c.allClosures)
	if c.edges != nil {
		c.resolveEdgeSlice(*c.edges)
	}
	for _, id := range c.localEdgeFns {
		if c.r.Entities[id].Kind == EntFn {
			c.resolveEdgeSlice(c.r.Fn(id).Edges)
		}
	}
	for _, list := range c.r.Instances {
		for i := range list {
			in := &list[i]
			if in.File != c.f || in.In != c.fn {
				continue
			}
			for j := range in.Args {
				in.Args[j] = c.vars.resolve(in.Args[j])
			}
		}
	}
}

// finishBody settles integer locals, replays deferred resolution, and closes the body boundary.
func (c *checker) finishBody() {
	c.settleIntLocals(0)
	c.replayDeferredActions()
	c.resolveDeferredInterps()
	c.resolveDeferredUnary()
	c.closeKeepVars()
	c.resolvePendingCtorPaths()
	c.injectPendingNodes()
	c.finalizing = true
	c.finishWith(false)
	c.resolveBodyStructures()
	c.noteTaskUses()
}
