package sem

import "kigumi/internal/compiler/syntax"

// captureSite keeps ctx and idx valid even after ctx.list is copied into
// ClosureInfo.Captures, so a write discovered later can still find the entry.
type captureSite struct {
	ctx *lambdaCtx
	idx int
}

func (c *checker) noteCapture(n syntax.NodeID, ent EntityID, found ScopeID) {
	for i := len(c.lambdas) - 1; i >= 0; i-- {
		ctx := c.lambdas[i]
		if c.scopeWithin(found, ctx.scope) {
			return
		}
		if _, ok := ctx.captured[ent]; ok {
			c.deferCaptureReserve(ctx, n, ent)
			continue
		}
		e := &c.r.Entities[ent]
		mode := capMove
		if c.copyNow(e.Type) {
			mode = capCopy
		}
		switch {
		case ctx.immediate:
			if mode == capMove {
				mode = capBorrow
			}
		// A plain `self` has no write-back cell, so it is lent like a `&T` param.
		case c.r.Types.CarriesBorrow(c.vars.resolve(e.Type)), mode == capMove && plainSelfReceiver(e):
			c.errAt(n, cClosureCapturesRef, e.Name)
			ctx.refCapture = true
		case c.r.typeHasLifetime(e.Type):
			// A non-immediate closure can escape its call, so a captured
			// borrow-carrying value would outlive its owner.
			c.errAt(n, cLifetimeEscapes, c.r.TypeString(e.Type), "a closure")
		case c.r.rejectTaskHolder(c.f, n, e.Type, cTaskHandleCaptured, e.Name):
		case c.r.holdsDriver(e.Type):
			c.errAt(n, cDriverCaptured, e.Name)
		case c.restrictedEntity(ent):
			c.errAt(n, cEscapingCaptured, c.r.Entities[c.aliasChase(ent)].Name, c.r.escapingForm(c.aliasChase(ent)))
		}
		if mode == capMove {
			c.deferCaptureReserve(ctx, n, ent)
		}
		// A write checked before this capture never promotes it, so the capture starts shared.
		if mode == capCopy && c.startsShared(ctx, n, ent) {
			mode = capCell
			e.Flags |= EfCapturedMut
		}
		// A `mut self` receiver is the caller's write-back cell, so a closure over it shares that cell.
		if lentReceiver(e) {
			mode = capCell
		}
		if mode == capMove && e.Flags&EfCapturedMut != 0 {
			if ctx.keptMut == nil {
				ctx.keptMut = map[EntityID]syntax.NodeID{}
			}
			ctx.keptMut[ent] = n
		}
		ctx.captured[ent] = len(ctx.list)
		ctx.list = append(ctx.list, Capture{Local: ent, Mode: mode, OwnCell: mode == capMove && c.ownCellAbove(i, ent)})
		c.captureSites[ent] = append(c.captureSites[ent], captureSite{ctx: ctx, idx: len(ctx.list) - 1})
		c.noteOpenCapture(ctx, n, ent)
	}
}

func (c *checker) capturedHere(ent EntityID) bool {
	if len(c.lambdas) == 0 {
		return false
	}
	_, ok := c.lambdas[len(c.lambdas)-1].captured[ent]
	return ok
}

func (c *checker) noteCaptureWrite(n syntax.NodeID, ent EntityID, selfCall bool) {
	// A write rooted at a parameter changes storage the caller lent us,
	// whether directly or through a `&mut`; a fresh local stays internal.
	if c.r.Entities[ent].Kind == EntParam && (c.r.Entities[ent].Flags&(EfSelf|EfMut) == EfSelf|EfMut || c.paramBackedByCaller(ent, n)) {
		c.edge(EffectEdge{Kind: EdgeMutateCaller, Target: ent, Node: n})
	}
	// A local that moved a parameter's value still holds what the caller lent,
	// so writing through the `&mut` inside it changes the caller too.
	if c.r.Entities[ent].Kind == EntLocal && c.localReachesCaller(ent, n) {
		c.edge(EffectEdge{Kind: EdgeMutateCaller, Target: ent, Node: n})
	}
	if root := c.heldLambdaParam(ent); root != 0 {
		c.edge(EffectEdge{Kind: EdgeMutateCaller, Target: root, Node: n})
	}
	// A write through a borrow changes the referent, not the local.
	if c.r.Types.Kind(c.r.Entities[ent].Type) == KRef {
		return
	}
	c.noteLambdaWrite(ent)
	c.noteLocalWrite(n, ent)
	// Writing a local declared in this function changes no caller state; the
	// closure's mutation is part of the local's value, not an external effect.
	if c.capturedHere(ent) && c.r.Entities[ent].Kind != EntLocal {
		c.edge(EffectEdge{Kind: EdgeMutateCaller, Target: ent, Node: n})
	}
	c.promoteCaptures(n, ent, selfCall)
}

// localReachesCaller reports whether a write at n through local ent lands in
// storage a parameter lent: the local was initialized from (or rebound to) a
// parameter that carries a `&mut`, possibly wrapped in a record.
func (c *checker) localReachesCaller(ent EntityID, n syntax.NodeID) bool {
	if !c.holdsLentRef(c.r.Entities[ent].Type) {
		return false
	}
	roots, _ := c.exclusiveRoots(ent, 0)
	for _, root := range roots {
		if root == ent {
			continue
		}
		e := &c.r.Entities[root]
		if e.Kind != EntParam || e.Parent != c.fn {
			continue
		}
		if c.paramLends(root) {
			return true
		}
	}
	return false
}

// heldLambdaParam is the innermost closure's own parameter whose `&mut` a write through local ent reaches, or 0.
func (c *checker) heldLambdaParam(ent EntityID) EntityID {
	if c.r.Entities[ent].Kind != EntLocal || len(c.lambdas) == 0 || !c.holdsLentRef(c.r.Entities[ent].Type) {
		return 0
	}
	roots, _ := c.exclusiveRoots(ent, 0)
	for _, root := range roots {
		if root != ent && c.ownLambdaParam(root) >= 0 && c.paramLends(root) {
			return root
		}
	}
	return 0
}

// markImmediate records a lambda passed to a verified non-escaping parameter; only then may its
// captures borrow instead of move, since the callee's contract guarantees it won't outlive the call.
func (c *checker) markImmediate(lambda syntax.NodeID, nonEscaping bool) {
	if !nonEscaping {
		return
	}
	if c.argLambda == nil {
		c.argLambda = map[syntax.NodeID]bool{}
	}
	c.argLambda[lambda] = true
}

func (c *checker) scopeWithin(s, root ScopeID) bool {
	for ; s != 0; s = c.r.Scopes[s].Parent {
		if s == root {
			return true
		}
	}
	return false
}

func closureCopy(caps []Capture) bool {
	for _, cap := range caps {
		if cap.Mode == capMove || cap.Mode == capRetain || cap.Mode == capBorrow || cap.Mode == capRead {
			return false
		}
	}
	return true
}

// closureErase coerces a closure to a plain fn type; recheckErasures judges the captures again once the body is done.
func (c *checker) closureErase(n syntax.NodeID, closure EntityID, want TypeID) ([]CoStep, bool) {
	info := c.r.closure(closure)
	if !c.sameFnShape(info.Sig, want) {
		return nil, false
	}
	c.refScopeContract(n, c.r.Types.Closure(closure), want)
	if i, ok := c.firstEscapeMismatch(info.Sig, want); ok {
		c.errAt(n, cEscapingCoerce, c.typeText(info.Sig), i+1, c.typeText(want))
		return nil, true
	}
	c.settleOpenCaptures()
	if !c.eraseCaptures(n, closure, want, ruleFull) {
		return nil, true
	}
	c.noteErasure(n, closure, want)
	need := Effects(c.r.Types.Node(want).Flags) & (EffPure | EffNoalloc)
	if need != 0 {
		c.edge(EffectEdge{Kind: EdgeContract, Target: closure, Mods: need, Node: n})
	}
	switch {
	case len(info.Captures) > 0:
		c.edge(EffectEdge{Kind: EdgeAlloc, Type: want, From: c.r.Types.Closure(closure), Node: n})
	case c.r.envUse.outer[closure] != nil:
		c.edge(EffectEdge{Kind: EdgeAlloc, Type: want, From: c.r.Types.Closure(closure), Node: n, Why: whyEnvErase})
	}
	return []CoStep{{CoClosureErase, want}}, true
}

// sameFnShape judges two fn signatures interchangeable for closure erasure and Fn/FnMut/FnOnce satisfaction by the
// same match a fn coercion uses, ignoring escaping-vs-plain mismatches: enforced separately at call sites.
func (c *checker) sameFnShape(got, want TypeID) bool { return c.fitsErased(got, want, true) }

// exactFnShape keeps reference lifetimes apart, for a C function pointer, which carries no erasure proof.
func (c *checker) exactFnShape(got, want TypeID) bool {
	tt := c.r.Types
	g, w := tt.Node(c.vars.resolve(got)), tt.Node(c.vars.resolve(want))
	if len(g.Args) != len(w.Args) || g.Flags&fnVariadic != w.Flags&fnVariadic {
		return false
	}
	mark := c.vars.mark()
	for i := range g.Args {
		if !c.vars.unifyIgnoringEscaping(g.Args[i], w.Args[i]) {
			c.vars.rollback(mark)
			return false
		}
	}
	if !c.vars.unifyIgnoringEscaping(g.Elem, w.Elem) {
		c.vars.rollback(mark)
		return false
	}
	return true
}

func lentReceiver(e *Entity) bool {
	const want = EfSelf | EfMut
	return e.Flags&want == want && e.Flags&EfMove == 0
}

func plainSelfReceiver(e *Entity) bool {
	return e.Flags&(EfSelf|EfMut|EfMove) == EfSelf
}
