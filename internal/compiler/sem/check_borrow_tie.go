package sem

// A result naming only lifetimes the parameters carry, and pointing at nothing a lent referent owns, keeps no lent reference.
func (r *Result) tieAbsent(cb TypeID) bool {
	tt := r.Types
	n := tt.Node(cb)
	lifetimes := map[EntityID]bool{}
	inline := map[TypeID]bool{}
	for _, a := range n.Args {
		for _, p := range tt.Params(a) {
			lifetimes[p] = r.typeParam(p).IsLifetime
		}
		if tt.Kind(a) == KRef && !r.inlineTypes(tt.Node(a).Elem, inline) {
			return false
		}
	}
	for _, p := range tt.Params(n.Elem) {
		if r.typeParam(p).IsLifetime && !lifetimes[p] {
			return false
		}
	}
	var refs []TypeID
	if !r.resultRefs(n.Elem, &refs, map[TypeID]bool{}, false) {
		return false
	}
	for _, y := range refs {
		if inline[y] {
			return false
		}
	}
	return true
}

func (r *Result) inlineTypes(t TypeID, set map[TypeID]bool) bool {
	if set[t] {
		return true
	}
	set[t] = true
	tt := r.Types
	n := tt.Node(t)
	switch n.Kind {
	case KPrim, KRef, KConst, KUntyped:
		return true
	case KParam:
		return r.typeParam(n.Ent).IsLifetime
	case KNamed:
		if n.Ent == tt.futureEnt {
			return false
		}
		if r.Entities[n.Ent].Kind == EntType && !r.declInline(n, set) {
			return false
		}
	default:
		return false
	}
	for _, a := range n.Args {
		if !r.inlineTypes(a, set) {
			return false
		}
	}
	return true
}

func (r *Result) declInline(n typeNode, set map[TypeID]bool) bool {
	return r.declTypes(n, func(t TypeID) bool { return r.inlineTypes(t, set) })
}

func (r *Result) declTypes(n typeNode, f func(TypeID) bool) bool {
	info := r.typeDecl(n.Ent)
	subst := instSubst(info.Params, n.Args)
	tt := r.Types
	if info.Underlying != 0 && !f(tt.Subst(info.Underlying, subst)) {
		return false
	}
	for _, fld := range info.Fields {
		if !f(tt.Subst(r.Entities[fld].Type, subst)) {
			return false
		}
	}
	for _, v := range info.Variants {
		for _, p := range r.variant(v).Payload {
			if !f(tt.Subst(p, subst)) {
				return false
			}
		}
	}
	return true
}

func (r *Result) resultRefs(t TypeID, out *[]TypeID, seen map[TypeID]bool, held bool) bool {
	if seen[t] {
		return true
	}
	seen[t] = true
	tt := r.Types
	n := tt.Node(t)
	switch n.Kind {
	case KPrim, KConst, KUntyped:
		return true
	case KParam:
		return r.typeParam(n.Ent).IsLifetime
	case KRef:
		if n.Lifetime == 0 && !held || n.Lifetime != 0 && tt.Kind(n.Lifetime) != KParam {
			return false
		}
		*out = append(*out, n.Elem)
		return r.resultRefs(n.Elem, out, seen, held)
	case KNamed:
		if n.Ent == tt.futureEnt {
			return false
		}
		if r.Entities[n.Ent].Kind == EntType && !r.declTypes(n, func(x TypeID) bool { return r.resultRefs(x, out, seen, r.bearsLifetime(n.Ent)) }) {
			return false
		}
	default:
		return false
	}
	for _, a := range n.Args {
		if !r.resultRefs(a, out, seen, held) {
			return false
		}
	}
	return true
}

func (r *Result) bearsLifetime(ent EntityID) bool {
	for _, p := range r.typeDecl(ent).Params {
		if r.typeParam(p).IsLifetime {
			return true
		}
	}
	return false
}
