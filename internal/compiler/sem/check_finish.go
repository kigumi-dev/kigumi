package sem

import (
	"maps"
	"slices"

	"kigumi/internal/compiler/syntax"
)

// finish closes a full expression: every type recorded since the last
// boundary is substituted to its final, defaulted form.
func (c *checker) finish() { c.finishWith(false) }

func (c *checker) finishWith(nested bool) {
	c.bindCallableConstraints()
	c.bindIfaceConstraints(0, true)
	c.vars.settle(c)
	c.settleOpenCaptures()
	c.settleBorrows()
	c.settleAllocs()
	c.settleInline()
	c.checkConstraints()
	c.runFFIValueChecks()
	c.runTruncateValueChecks()
	c.resolveClosures(c.closures[c.closureBase:])
	c.resolveTouched(c.touched[c.touchedBase:])
	c.drainSites(false)
	c.settleRtUses()
	c.keepUnsettled()
	c.vars.boundary()
	if nested {
		return
	}
	c.closures = c.closures[:c.closureBase]
	c.touched = c.touched[:c.touchedBase]
}

func (c *checker) resolveClosures(ids []EntityID) {
	for _, id := range ids {
		info := c.r.closure(id)
		info.Ret = c.vars.resolve(info.Ret)
		info.Sig = c.vars.resolve(info.Sig)
	}
}

func (c *checker) resolveTouched(nodes []syntax.NodeID) {
	var futures []taskFutureCall
	for _, n := range nodes {
		if !c.finalizing && c.nodeHasOpenKeep(n) {
			c.deferTouchedNode(n)
			continue
		}
		c.info.Types[n] = c.vars.resolve(c.info.Types[n])
		c.r.noteTaskContainerType(c.fn, c.info.Types[n])
		stored := c.r.checkBorrowArgs(c.f, c.fn, n, c.info.Types[n])
		// Bindings keep the resolved type too; the backends read it from
		// the entity, not from the node.
		if def := c.info.Defs[n]; def != 0 {
			e := &c.r.Entities[def]
			e.Type = c.vars.resolve(e.Type)
			if c.r.Types.Kind(e.Type) == KUntyped {
				e.Type = defaultOf(e.Type)
			}
		}
		if co, ok := c.info.Coerce[n]; ok {
			co.From = c.vars.resolve(co.From)
			for i := range co.Steps {
				co.Steps[i].To = c.vars.resolve(co.Steps[i].To)
			}
			c.info.Coerce[n] = co
			c.r.noteTaskConversions(c.fn, c.f, n, co)
		}
		if inst, ok := c.info.ItemInst[n]; ok {
			for i := range inst {
				inst[i] = c.vars.resolve(inst[i])
			}
		}
		if _, ok := c.info.Calls[n]; !ok {
			c.checkInstSite(n, 0, stored)
		}
		if call, ok := c.info.Calls[n]; ok {
			for i := range call.Inst {
				call.Inst[i] = c.vars.resolve(call.Inst[i])
			}
			if call.Box != 0 {
				call.Box = c.vars.resolve(call.Box)
			}
			c.info.Calls[n] = call
			c.checkInstSite(n, call.Kind, stored)
			if call.Kind == CallFnValue {
				c.noteOpaqueArgs(n)
			}
			c.r.checkLifetimeEscapeType(c.f, n, c.info.Types[n], map[TypeID]bool{})
			c.r.checkTaskEscapeCall(c.f, n, call)
			c.r.noteSpawnArgs(c.f, n, call)
			futures = append(futures, c.taskFutureOf(c.f, n, call, c.info.Types[n])...)
		}
	}
	c.r.checkTaskFutures(c.f, futures)
}

// A fn value or a witness site keeps only the callback rule, since no call supplies its own parameters.
func (c *checker) checkInstSite(n syntax.NodeID, kind CallKind, stored bool) {
	sites := c.instSites[n]
	if len(sites) == 0 {
		return
	}
	delete(c.instSites, n)
	for _, site := range sites {
		own := site.fn == c.info.Calls[n].Callee && !c.r.isRequirement(site.fn)
		d := deferredSite{n: n, site: site}
		switch kind {
		case CallFn, CallMethod, CallAssoc, CallFnItem:
			d.strict, d.call = own && !stored, own
		}
		c.deferred = append(c.deferred, d)
	}
	c.drainSites(false)
}

// drainSites checks the sites whose types are settled; a method value or fn value keeps variables a later call fixes.
func (c *checker) drainSites(final bool) {
	pending := c.deferred
	c.deferred = nil
	for _, d := range pending {
		d.site.subst = c.resolvedSubst(d.site.subst)
		if !final && slices.ContainsFunc(slices.Collect(maps.Values(d.site.subst)), c.r.Types.ContainsVar) {
			c.deferred = append(c.deferred, d)
			continue
		}
		c.r.noteHolderSite(c.f, c.fn, d.n, d.site)
		c.r.checkBorrowInst(c.f, d.n, d.site, d.strict, d.call)
	}
}

func (c *checker) resolvedSubst(s map[EntityID]TypeID) map[EntityID]TypeID {
	out := make(map[EntityID]TypeID, len(s))
	for p, t := range s {
		out[p] = c.vars.resolve(t)
	}
	return out
}
