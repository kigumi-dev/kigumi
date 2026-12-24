package sem

import "kigumi/internal/compiler/syntax"

// settleDeps drops the dependencies the node's own call sites settle: a callback, a field binding or a
// witness callback edge for the slot. A dependency the node itself declares (own) is never settled here.
func settleDeps(merged, own []OpDep, edges []EffectEdge, r *Result) []OpDep {
	if len(merged) == 0 {
		return nil
	}
	var out []OpDep
	for _, d := range merged {
		if !settled(d, edges, r) {
			out = insertDep(out, d)
		}
	}
	return out
}

func settled(d OpDep, edges []EffectEdge, r *Result) bool {
	for _, e := range edges {
		switch d.Kind {
		case DepParam:
			if (e.Kind == EdgeCallback || e.Kind == EdgeParamCall) && e.Param == d.Ent {
				return true
			}
		case DepField:
			if e.Kind != EdgeFieldBind || e.Param == 0 {
				continue
			}
			if key, ok := r.fieldKeyByEnt[e.Param]; ok && key.Ent == d.Ent && key.Field == d.Field {
				return true
			}
		case DepWitness:
			if e.Kind == EdgeCallback && e.Why == whyWitnessCallback {
				return true
			}
		}
	}
	return false
}

// instantiateDrops replaces the callee's pending type-parameter drops with the drops of the types
// this call site instantiates them with; a drop whose type argument is unknown here stays pending.
func (r *Result) instantiateDrops(from OpSummary, e EffectEdge) OpSummary {
	pending := false
	for _, d := range from.Deps {
		pending = pending || d.Kind == DepDrop
	}
	if !pending {
		return from
	}
	subst := r.siteSubst(e)
	out := from
	out.Deps = nil
	for _, d := range from.Deps {
		t, ok := subst[d.Ent]
		if d.Kind != DepDrop || !ok {
			out.Deps = insertDep(out.Deps, d)
			continue
		}
		out = mergeOp(out, r.dropOpSummary(t))
	}
	return out
}

// siteSubst is the type arguments the call at e instantiates its callee with.
func (r *Result) siteSubst(e EffectEdge) map[EntityID]TypeID {
	if r.opSites == nil {
		r.opSites = map[opSiteKey]map[EntityID]TypeID{}
		for _, s := range r.recoverable.sites {
			r.opSites[opSiteKey{s.file, s.node, s.fn}] = s.subst
		}
	}
	return r.opSites[opSiteKey{e.File, e.Node, e.Target}]
}

type opSiteKey struct {
	file FileID
	node syntax.NodeID
	fn   EntityID
}
