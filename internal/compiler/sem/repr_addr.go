package sem

func (r *Result) AddrAgg(t TypeID) bool {
	return t != 0 && r.DirectAgg(t) && !r.CountedAgg(t) && !r.DirectAdt(t) && !r.DirectClosure(t)
}

func (r *Result) DirectRefParamSlot(fn, p EntityID) bool {
	return p != 0 && r.Entities[fn].Kind == EntFn && r.DirectCarried(fn) && !r.ctxParam(fn, p) && r.overwriteSafe(p)
}

// A write through an address changes the object in place, which only a type whose copies are always real can take.
func (r *Result) overwriteSafe(p EntityID) bool {
	t := r.Entities[p].Type
	switch {
	case r.Types.Kind(t) == KRef && r.Types.RefMut(t):
		t = r.Types.Node(t).Elem
	case r.Types.Kind(t) != KRef && r.IsMutSelf(p):
	default:
		return true
	}
	w, byParam := r.writableInside(t)
	return w && !byParam
}
