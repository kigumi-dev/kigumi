package sem

func (r *Result) CopyAllocates(t TypeID) bool {
	t = r.underlyingRepr(t)
	switch n := r.Types.Node(t); n.Kind {
	case KParam:
		return true
	case KNamed:
		if n.Ent == r.langItem(0, 0, "FixedArray") {
			return true
		}
		switch r.typeDecl(n.Ent).Form {
		case FormRecord, FormAdt:
			return true
		}
	}
	return false
}

// RefCopyAllocates reports a counted value whose copy copies a boxed element.
func (r *Result) RefCopyAllocates(t TypeID) bool {
	if !r.CountedAgg(t) {
		return false
	}
	if elem, _, ok := r.fixedArrayShape(t); ok {
		return r.slotCopyAllocates(elem)
	}
	for _, v := range r.AggVariants(t) {
		for _, pt := range r.AggPayload(t, v) {
			if r.slotCopyAllocates(pt) {
				return true
			}
		}
	}
	return false
}

func (r *Result) slotCopyAllocates(t TypeID) bool {
	switch {
	case r.countedLeaf(t):
		return r.CopyAllocates(t)
	case r.CountedAgg(t):
		return r.RefCopyAllocates(t)
	}
	return false
}
