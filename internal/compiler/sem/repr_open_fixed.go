package sem

// OpenFixed reports a [T; N] inside t, through fields and payloads, whose length is still a const parameter.
func (r *Result) OpenFixed(t TypeID) bool { return r.openFixed(t, 0) }

type openFixedKey struct {
	t     TypeID
	depth int
}

func (r *Result) openFixed(t TypeID, depth int) bool {
	if t == 0 || depth > 6 {
		return false
	}
	key := openFixedKey{t, depth}
	if v, ok := r.openFixedMemo.Load(key); ok {
		return v.(bool)
	}
	open := r.openFixedUncached(t, depth)
	r.openFixedMemo.Store(key, open)
	return open
}

func (r *Result) openFixedUncached(t TypeID, depth int) bool {
	tt := r.Types
	n := tt.Node(t)
	if n.Kind != KNamed {
		if r.openFixed(n.Elem, depth+1) {
			return true
		}
		for _, a := range n.Args {
			if r.openFixed(a, depth+1) {
				return true
			}
		}
		return false
	}
	if r.isFixedArray(t) {
		return len(n.Args) == 2 && (!tt.IsConst(n.Args[1]) || r.openFixed(n.Args[0], depth+1))
	}
	for _, a := range n.Args {
		if r.openFixed(a, depth+1) {
			return true
		}
	}
	info := r.typeDecl(n.Ent)
	subst := instSubst(info.Params, n.Args)
	var inner []TypeID
	switch info.Form {
	case FormRecord:
		inner = r.fieldTypes(info, subst)
	case FormAdt:
		for _, v := range info.Variants {
			inner = append(inner, r.payloadTypes(v, subst)...)
		}
	}
	for _, it := range inner {
		if r.openFixed(it, depth+1) {
			return true
		}
	}
	return false
}
