package sem

import "slices"

// uniqueOpaque are the opaque std types whose value owns its contents, so a copy handed away shares no slot.
var uniqueOpaque = []string{"Array", "Box", "Uninit", "FixedArray"}

// HoldsStore reports whether a call that receives a value of t gets a mutable path (`&mut`, a shared handle, a closure
// capture) to a slot that can keep a reference or a Future, so what it stores outlives the call.
func (r *Result) HoldsStore(t TypeID) bool {
	return r.mutablePath(t, map[TypeID]bool{})
}

func (r *Result) mutablePath(t TypeID, seen map[TypeID]bool) bool {
	if t == 0 || seen[t] {
		return false
	}
	seen[t] = true
	n := r.Types.Node(t)
	switch n.Kind {
	case KRef:
		return r.Types.RefMut(t) && r.slotKeeps(n.Elem, map[TypeID]bool{}) || r.mutablePath(n.Elem, seen)
	case KIface:
		return r.ifacePath(t, seen)
	case KClosure:
		return n.Ent != 0 && r.closureMutablePath(n.Ent, seen)
	case KFn, KPtr, KParam, KPrim, KUntyped, KVar, KPoison, KConst, KRtType:
		return false
	}
	if n.Ent == r.Types.futureEnt {
		return false
	}
	if r.Entities[n.Ent].Kind == EntType {
		if info := r.typeDecl(n.Ent); info.Form == FormOpaque && !slices.Contains(uniqueOpaque, r.Entities[n.Ent].Name) {
			if slices.ContainsFunc(n.Args, func(a TypeID) bool { return r.slotKeeps(a, map[TypeID]bool{}) }) {
				return true
			}
		}
		if r.declMutablePath(n.Ent, seen) {
			return true
		}
	}
	return slices.ContainsFunc(n.Args, func(a TypeID) bool { return r.mutablePath(a, seen) })
}

// ifacePath: a boxed value's contents are unknown, so an interface value is a mutable path unless every requirement
// neither takes nor returns a store-capable slot or a mutable path; generic requirements and default methods count.
func (r *Result) ifacePath(t TypeID, seen map[TypeID]bool) bool {
	tt := r.Types
	n := tt.Node(t)
	subst := r.ifaceInstSubst(t, t)
	for _, req := range r.iface(n.Ent).Reqs {
		if len(r.Fn(req).TypeParams) > 0 || r.Fn(req).Body != 0 {
			return true
		}
		sig := tt.Node(tt.Subst(r.Fn(req).Sig, subst))
		for _, a := range append([]TypeID{sig.Elem}, sig.Args...) {
			if r.slotKeeps(a, map[TypeID]bool{}) || r.mutablePath(a, seen) {
				return true
			}
		}
	}
	return false
}

func (r *Result) closureMutablePath(id EntityID, seen map[TypeID]bool) bool {
	for _, c := range r.closure(id).Captures {
		ct := r.Entities[c.Local].Type
		if (c.Mode == CapBorrow || c.Mode == CapCell) && r.slotKeeps(ct, map[TypeID]bool{}) || r.mutablePath(ct, seen) {
			return true
		}
	}
	return false
}

func (r *Result) declMutablePath(ent EntityID, seen map[TypeID]bool) bool {
	info := r.typeDecl(ent)
	return info.Underlying != 0 && r.mutablePath(info.Underlying, seen) ||
		slices.ContainsFunc(info.Fields, func(f EntityID) bool { return r.mutablePath(r.Entities[f].Type, seen) }) ||
		slices.ContainsFunc(info.Variants, func(v EntityID) bool {
			return slices.ContainsFunc(r.variant(v).Payload, func(p TypeID) bool { return r.mutablePath(p, seen) })
		})
}

// slotKeeps reports whether a slot of type t can hold a reference or a Future, directly or through a closure or an
// interface value, whose contents are unknown.
func (r *Result) slotKeeps(t TypeID, seen map[TypeID]bool) bool {
	if t == 0 || seen[t] {
		return false
	}
	seen[t] = true
	n := r.Types.Node(t)
	switch n.Kind {
	case KRef, KClosure, KIface:
		return true
	case KFn, KPtr, KParam, KPrim, KUntyped, KVar, KPoison, KConst, KRtType:
		return false
	}
	if n.Ent == r.Types.futureEnt {
		return true
	}
	if r.Entities[n.Ent].Kind == EntType {
		info := r.typeDecl(n.Ent)
		if info.Form == FormOpaque && slices.ContainsFunc(info.Params, func(p EntityID) bool { return r.typeParam(p).IsLifetime }) {
			return true
		}
		if info.Underlying != 0 && r.slotKeeps(info.Underlying, seen) ||
			slices.ContainsFunc(info.Fields, func(f EntityID) bool { return r.slotKeeps(r.Entities[f].Type, seen) }) ||
			slices.ContainsFunc(info.Variants, func(v EntityID) bool {
				return slices.ContainsFunc(r.variant(v).Payload, func(p TypeID) bool { return r.slotKeeps(p, seen) })
			}) {
			return true
		}
	}
	return slices.ContainsFunc(n.Args, func(a TypeID) bool { return r.slotKeeps(a, seen) })
}
