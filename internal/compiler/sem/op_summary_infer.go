package sem

import "slices"

// inferOpSummaries computes every node's OpSummary to a fixpoint, the same
// monotone-least-fixpoint shape as inferSummaries.
func (r *Result) inferOpSummaries(nodes []EntityID) {
	reqImpls := r.ifaceReqImpls()
	var inferred []EntityID
	for _, id := range nodes {
		if _, fixed := r.opFixedSummary(id); !fixed {
			inferred = append(inferred, id)
		}
	}
	for changed := true; changed; {
		changed = false
		// A type's drop summary is built from destructor and field summaries,
		// which this pass grows. Reusing the previous pass's memo would feed
		// callers a stale summary, so each pass derives a fresh memo; the
		// per-type neutral seed still breaks recursion.
		r.opDropMemo = map[TypeID]OpSummary{}
		for _, id := range inferred {
			next := r.computeOpSummary(id, reqImpls)
			cur := r.opSummaryPtr(id)
			// Full equality, not just Maybe: a cause can still refine after Maybe itself stops changing.
			if !cur.sameAs(next) {
				*cur, changed = next, true
			}
		}
	}
}

// computeOpSummary rebuilds id's summary from its own fixed edge list each
// pass, keeping the recorded first cause independent of iteration order.
func (r *Result) computeOpSummary(id EntityID, reqImpls map[EntityID][]EntityID) OpSummary {
	s := OpSummary{Known: true}
	var own []OpDep
	if r.Entities[id].Kind == EntFn {
		info := r.Fn(id)
		for _, p := range info.CalledParams {
			own = insertDep(own, OpDep{Kind: DepParam, Ent: p})
		}
		for _, k := range info.CalledFieldParams {
			own = insertDep(own, OpDep{Kind: DepField, Ent: k.Param, Field: k.Field})
		}
		for _, k := range info.CalledWitnessReqs {
			own = insertDep(own, OpDep{Kind: DepWitness, Req: k.Req})
		}
	}
	edges := r.edgesOf(id)
	for _, e := range edges {
		r.applyOpEdge(&s, e, reqImpls)
	}
	s.Deps = unionDeps(own, settleDeps(s.Deps, own, edges, r))
	if r.Entities[id].Kind == EntFn && nonBlockingStd[r.stdKey(id)] {
		s.Facts[FactBlock] = OpFactState{}
	}
	return s
}

// isIfaceRequirement reports whether id is a method requirement owned by an interface.
func (r *Result) isIfaceRequirement(id EntityID) bool {
	p := r.Entities[id].Parent
	return p != 0 && r.Entities[p].Kind == EntInterface
}

// mergeRequirementImpls folds every implementation a static dispatch could land
// on. A receiver with a known witness narrows to it; an existential receiver
// with none falls back to the conformance pool, the same conservative set the
// root-bridge reachability uses.
func (r *Result) mergeRequirementImpls(s *OpSummary, e EffectEdge, reqImpls map[EntityID][]EntityID) {
	for _, impl := range r.requirementImpls(e, reqImpls) {
		ie := e
		ie.Target = impl
		mergeInto(s, r.opSummary(impl), ie, false)
	}
}

func (r *Result) requirementImpls(e EffectEdge, reqImpls map[EntityID][]EntityID) []EntityID {
	if e.Param != 0 {
		if w, ok := r.localWitness[e.Param]; ok {
			return w
		}
	} else if fn := r.ifaceRecvFn[literalEntKey{File: e.File, Node: e.Node}]; fn != 0 {
		if w, ok := r.ifaceResult[fn]; ok {
			return w
		}
	}
	return reqImpls[e.Target]
}

func (r *Result) applyOpEdge(s *OpSummary, e EffectEdge, reqImpls map[EntityID][]EntityID) {
	switch e.Kind {
	case EdgeAlloc:
		setDirect(s, FactAlloc, e, false)
	case EdgePanic:
		setDirect(s, FactPanic, e, false)
	case EdgeIO:
		setDirect(s, FactIO, e, false)
	case EdgeSuspend:
		setDirect(s, FactSuspend, e, false)
	case EdgeDrop:
		mergeInto(s, r.dropOpSummary(e.Type), e, false)
	case EdgeCall, EdgeWitness, EdgeKnownCall:
		if e.Target != 0 {
			mergeInto(s, r.instantiateDrops(r.opSummary(e.Target), e), e, false)
			if e.Kind == EdgeCall && r.isIfaceRequirement(e.Target) {
				r.mergeRequirementImpls(s, e, reqImpls)
			}
		}
	case EdgeCallback:
		r.applyCallbackOpEdge(s, e)
	case EdgeFieldBind:
		r.applyFieldBindOpEdge(s, e)
	case EdgeParamCall:
		s.Deps = insertDep(s.Deps, OpDep{Kind: DepParam, Ent: e.Target})
	case EdgeWitnessCall:
		s.Deps = insertDep(s.Deps, OpDep{Kind: DepWitness, Req: e.Target})
	case EdgeAsm:
		r.applyAsmOpEdge(s, e)
	}
}

// applyCallbackOpEdge mirrors edgeAllows' EdgeCallback case. e.Offloaded (set only for an offloading
// provider's work argument, e.g. BlockingPool.run) forces every merged fact Offloaded.
func (r *Result) applyCallbackOpEdge(s *OpSummary, e EffectEdge) {
	if e.Param != 0 && !slices.Contains(r.Fn(r.Entities[e.Param].Parent).CalledParams, e.Param) {
		return
	}
	if e.Target != 0 {
		mergeInto(s, r.opSummary(e.Target), e, e.Offloaded)
		return
	}
	setDirect(s, FactAlloc, e, e.Offloaded)
	for f := OpFact(0); f < numOpFacts; f++ {
		if f != FactAlloc {
			setUnknown(s, f, e, e.Offloaded)
		}
	}
}

// applyFieldBindOpEdge merges a concrete fn bound to a field that the callee
// actually calls. A field only written, never invoked, contributes nothing:
// EdgeFieldBind also carries stored values.
func (r *Result) applyFieldBindOpEdge(s *OpSummary, e EffectEdge) {
	if e.Target == 0 || e.Param == 0 {
		return
	}
	key, ok := r.fieldKeyByEnt[e.Param]
	if !ok || r.Entities[key.Ent].Kind != EntParam {
		return
	}
	fn := r.Entities[key.Ent].Parent
	if fn == 0 || r.Entities[fn].Kind != EntFn {
		return
	}
	fk := FieldParamKey{Param: key.Ent, Field: key.Field}
	if !slices.Contains(r.Fn(fn).CalledFieldParams, fk) && !slices.Contains(r.flow.fwdCalled[fn], fk) {
		return
	}
	mergeInto(s, r.opSummary(e.Target), e, false)
}

func setDirect(s *OpSummary, f OpFact, e EffectEdge, offloaded bool) {
	takeCause(&s.Facts[f], OpFactState{Maybe: true, Cause: OpCause{Edge: e}, Offloaded: offloaded})
}

func setUnknown(s *OpSummary, f OpFact, e EffectEdge, offloaded bool) {
	takeCause(&s.Facts[f], OpFactState{Maybe: true, Cause: OpCause{Edge: e, Unknown: true}, Offloaded: offloaded})
}

// mergeInto folds a callee/drop-glue summary into s under edge e, recording e as the cause; Deps
// propagate transitively, and offloaded forces every fact Offloaded regardless of from's own cause.
func mergeInto(s *OpSummary, from OpSummary, e EffectEdge, offloaded bool) {
	s.Deps = unionDeps(s.Deps, from.Deps)
	s.Untrusted = s.Untrusted || from.Untrusted
	s.Contracts = unionContracts(s.Contracts, from.Contracts)
	for f := OpFact(0); f < numOpFacts; f++ {
		if st := from.Facts[f]; st.Maybe {
			takeCause(&s.Facts[f], OpFactState{Maybe: true, Cause: OpCause{Edge: e, Unknown: st.Cause.Unknown}, InterruptUnsafe: st.InterruptUnsafe, Offloaded: offloaded || st.Offloaded, Contract: st.Contract})
		}
	}
}

// causeRank orders a fact's possible causes (unset < contracted < unknown < offloaded < direct) so a genuine
// direct cause can never be shadowed by an offloaded or contracted one reached first, whatever the edge order.
func causeRank(s OpFactState) int {
	switch {
	case !s.Maybe:
		return 0
	case s.Cause.Unknown:
		return 2
	case s.Offloaded:
		return 3
	case s.Contract:
		return 1
	default:
		return 4
	}
}

// takeCause picks a fact's recorded cause by rank, not by arrival order;
// within the same rank, the first cause wins.
func takeCause(dst *OpFactState, next OpFactState) {
	if causeRank(next) > causeRank(*dst) {
		*dst = next
	}
}
