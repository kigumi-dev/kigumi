package sem

import "slices"

// copyCond is a copied type, or an array element handed out in an Option (elem) that also needs its box.
type copyCond struct {
	typ  TypeID
	elem bool
}

func (c copyCond) allocates(r *Result, t TypeID) bool {
	if c.elem {
		// A scalar element comes out of the array op as a direct Option; anything else is copied or boxed.
		return !(r.RegScalar(t) && r.DirectAgg(r.Types.Option(t)))
	}
	return r.CopyAllocates(t)
}

// ownsParams reports whether every parameter is a type parameter fn (or its receiver) declares.
func (r *Result) ownsParams(fn EntityID, params []EntityID) bool {
	if r.Entities[fn].Kind != EntFn {
		return false
	}
	info := r.Fn(fn)
	for _, p := range params {
		if !slices.Contains(info.TypeParams, p) && !slices.Contains(info.RecvParams, p) && !slices.Contains(r.ownerParams(fn), p) {
			return false
		}
	}
	return true
}

// copyCondition: e is a copy of a type over owner's own type parameters, whose cost the instantiation decides.
func (r *Result) copyCondition(owner EntityID, e EffectEdge) bool {
	if e.Kind != EdgeAlloc || !copyWhy(e.Why) || e.Type == 0 {
		return false
	}
	params := r.Types.Params(e.Type)
	return len(params) > 0 && r.ownsParams(owner, params)
}

// CopyIsConditional reports whether copying t inside fn depends on fn's own type parameters,
// in which case the cost is decided per instantiation and no claim about the generic body holds.
func (r *Result) CopyIsConditional(fn EntityID, t TypeID) bool {
	params := r.Types.Params(t)
	return len(params) > 0 && r.ownsParams(fn, params)
}

// computeCopyConditions fills recoverable.conds with the types over each generic fn's own parameters that it copies.
func (r *Result) computeCopyConditions(nodes []EntityID) {
	conds := map[EntityID][]copyCond{}
	add := func(fn EntityID, c copyCond) bool {
		if slices.Contains(conds[fn], c) {
			return false
		}
		conds[fn] = append(conds[fn], c)
		return true
	}
	for _, id := range nodes {
		for _, e := range r.edgesOf(id) {
			if r.copyCondition(id, e) {
				add(id, copyCond{e.Type, e.Why == whyCopyElem})
			}
		}
	}
	for changed := true; changed; {
		changed = false
		for _, s := range r.recoverable.sites {
			for _, c := range conds[s.fn] {
				u := r.Types.Subst(c.typ, s.subst)
				if params := r.Types.Params(u); len(params) > 0 && r.ownsParams(s.owner, params) && add(s.owner, copyCond{u, c.elem}) {
					changed = true
				}
			}
		}
	}
	r.recoverable.conds = conds
}

// copyFault is the type s instantiates its callee with whose copy allocates, or that owner cannot defer to its callers.
func (r *Result) copyFault(owner EntityID, s pendingWitnessCallback) (TypeID, bool) {
	for _, c := range r.recoverable.conds[s.fn] {
		u := r.Types.Subst(c.typ, s.subst)
		params := r.Types.Params(u)
		switch {
		case len(params) == 0 && c.allocates(r, u):
			return u, true
		case len(params) > 0 && !r.ownsParams(owner, params):
			return u, true
		}
	}
	return 0, false
}

// badCopySiteOf is the first call in owner's body that instantiates a generic with a type whose copy allocates.
func (r *Result) badCopySiteOf(owner EntityID) (pendingWitnessCallback, TypeID, bool) {
	for _, i := range r.recoverable.byOwner[owner] {
		s := r.recoverable.sites[i]
		if t, bad := r.copyFault(owner, s); bad {
			return s, t, true
		}
	}
	return pendingWitnessCallback{}, 0, false
}
