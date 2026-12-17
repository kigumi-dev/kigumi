package sem

import "slices"

// A borrow named by a lifetime parameter is tracked through instantiation, so only anonymous ones count here.
func (r *Result) HoldsBorrow(t TypeID) bool {
	return r.borrowIn(t, &borrowWalk{seen: map[TypeID]bool{}})
}

type borrowWalk struct {
	seen    map[TypeID]bool
	dynamic bool
}

func (r *Result) borrowIn(t TypeID, walk *borrowWalk) bool {
	if t == 0 {
		return false
	}
	p := &r.Types.props[t]
	if p.borrow != 0 {
		return p.borrow > 0
	}
	if walk.seen[t] {
		return false
	}
	walk.seen[t] = true
	res := r.holdsBorrow(t, walk)
	// Closure captures can change between queries, including inside type arguments.
	if walk.dynamic {
		return res
	}
	p = &r.Types.props[t]
	p.borrow = -1
	if res {
		p.borrow = 1
	}
	return res
}

func (r *Result) holdsBorrow(t TypeID, walk *borrowWalk) bool {
	n := r.Types.Node(t)
	switch n.Kind {
	case KRef:
		return true
	case KClosure:
		walk.dynamic = true
		return r.closureHoldsBorrow(n, walk)
	case KFn, KPtr, KParam, KPrim, KUntyped, KVar, KPoison, KConst, KRtType:
		return false
	case KNamed, KIface:
		if n.Kind == KNamed && r.Entities[n.Ent].Kind == EntType {
			return r.namedArgsHoldBorrow(n, walk)
		}
	}
	return r.borrowIn(n.Elem, walk) || slices.ContainsFunc(n.Args, func(a TypeID) bool { return r.borrowIn(a, walk) })
}

// A lifetime argument names a borrow the fields already track.
func (r *Result) namedArgsHoldBorrow(n typeNode, walk *borrowWalk) bool {
	params := r.typeDecl(n.Ent).Params
	for i, a := range n.Args {
		if i < len(params) && r.typeParam(params[i]).IsLifetime {
			continue
		}
		if r.borrowIn(a, walk) {
			return true
		}
	}
	return false
}

// A lambda bounded by its call keeps nothing; a closure keeps what it captured by value.
func (r *Result) closureHoldsBorrow(n typeNode, walk *borrowWalk) bool {
	if n.Ent == 0 || r.closure(n.Ent).Immediate {
		return false
	}
	return slices.ContainsFunc(r.closure(n.Ent).Captures, func(c Capture) bool {
		return c.Mode != CapBorrow && c.Mode != CapRead && r.borrowIn(r.Entities[c.Local].Type, walk)
	})
}

// A callback signature cannot relate a named borrow or a pending Future to the reference the callback is lent.
func (r *Result) HoldsNamedBorrow(t TypeID) bool {
	return r.holdsNamed(t, map[EntityID]bool{})
}

func (r *Result) holdsNamed(t TypeID, open map[EntityID]bool) bool {
	n := r.Types.Node(t)
	switch n.Kind {
	case KRef:
		return true
	case KFn, KClosure, KPtr, KParam, KPrim, KUntyped, KVar, KPoison, KConst, KRtType:
		return false
	case KNamed:
		if n.Ent == r.Types.futureEnt {
			return true
		}
		if r.Entities[n.Ent].Kind == EntType && !r.Types.BorrowWrapper(n.Ent) && !open[n.Ent] {
			open[n.Ent] = true
			held := r.declHoldsNamed(n.Ent, open)
			delete(open, n.Ent)
			if held {
				return true
			}
		}
	}
	return slices.ContainsFunc(n.Args, func(a TypeID) bool { return r.Types.Kind(a) != KParam && r.holdsNamed(a, open) })
}

func (r *Result) declHoldsNamed(ent EntityID, open map[EntityID]bool) bool {
	info := r.typeDecl(ent)
	if info.Form == FormOpaque {
		return slices.ContainsFunc(info.Params, func(p EntityID) bool { return r.typeParam(p).IsLifetime })
	}
	return info.Underlying != 0 && r.holdsNamed(info.Underlying, open) ||
		slices.ContainsFunc(info.Fields, func(f EntityID) bool { return r.holdsNamed(r.Entities[f].Type, open) }) ||
		slices.ContainsFunc(info.Variants, func(v EntityID) bool {
			return slices.ContainsFunc(r.variant(v).Payload, func(p TypeID) bool { return r.holdsNamed(p, open) })
		})
}
