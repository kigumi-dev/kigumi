package sem

import "kigumi/internal/compiler/syntax"

// holdsDriver skips closures: their captures are checked where the closure is built.
func (r *Result) holdsDriver(t TypeID) bool {
	if v, ok := r.driverHolds[t]; ok {
		return v
	}
	v := r.walkDriver(t, map[TypeID]bool{})
	if r.driverHolds == nil {
		r.driverHolds = map[TypeID]bool{}
	}
	r.driverHolds[t] = v
	return v
}

func (r *Result) walkDriver(t TypeID, seen map[TypeID]bool) bool {
	if t == 0 || t == TyPoison || seen[t] {
		return false
	}
	seen[t] = true
	n := r.Types.Node(t)
	switch n.Kind {
	case KFn, KClosure:
		return false
	case KNamed:
		if r.Entities[n.Ent].Kind == EntType {
			if r.isStdTaskEnt(n.Ent, "Driver") {
				return true
			}
			if r.walkNamedDriver(n.Ent, n.Args, seen) {
				return true
			}
		}
	}
	if r.walkDriver(n.Elem, seen) {
		return true
	}
	for _, a := range n.Args {
		if r.walkDriver(a, seen) {
			return true
		}
	}
	return false
}

func (r *Result) walkNamedDriver(ent EntityID, args []TypeID, seen map[TypeID]bool) bool {
	decl := r.typeDecl(ent)
	subst := instSubst(decl.Params, args)
	switch decl.Form {
	case FormDefined:
		return r.walkDriver(r.Types.Subst(decl.Underlying, subst), seen)
	case FormRecord, FormResource:
		for _, fld := range decl.Fields {
			if r.walkDriver(r.Types.Subst(r.field(fld).Type, subst), seen) {
				return true
			}
		}
	case FormAdt:
		for _, v := range decl.Variants {
			for _, pt := range r.variant(v).Payload {
				if r.walkDriver(r.Types.Subst(pt, subst), seen) {
					return true
				}
			}
		}
	}
	return false
}

// rejectDriverHolder reports E2333 at n when a value of t holds a Driver.
func (r *Result) rejectDriverHolder(f FileID, n syntax.NodeID, t TypeID, where string) {
	if r.holdsDriver(t) {
		r.errAt(f, n, cDriverReturned, r.TypeString(t), where)
	}
}
