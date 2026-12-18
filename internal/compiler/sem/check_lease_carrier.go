package sem

import "kigumi/internal/compiler/syntax"

type leaseReturn struct {
	f  FileID
	n  syntax.NodeID
	fn EntityID
	t  TypeID
}

func (r *Result) ffiStoredType(t TypeID) TypeID {
	n := r.Types.Node(t)
	if n.Kind != KNamed || len(n.Args) != 1 {
		return 0
	}
	e := r.Entities[n.Ent]
	if r.Packages[e.Pkg].Path != "std/ffi" {
		return 0
	}
	switch e.Name {
	case "Pin", "CValue", "HandleTable", "FfiHandle":
		return n.Args[0]
	}
	return 0
}

func (r *Result) leaseCarrier(t TypeID) bool {
	return r.mayContainPtr(t, map[TypeID]bool{}) || r.mayContainFn(t, map[TypeID]bool{})
}

func (r *Result) checkLeaseReturns() {
	for _, s := range r.leaseReturns {
		_, _, holds := r.hiddenIn(r.leaseInterfaces(s.t), func(impl taskImpl) (bool, []TypeID) {
			return r.leaseCarrier(impl.t), r.leaseInterfaces(impl.t)
		})
		if holds {
			r.errAt(s.f, s.n, cCarrierLeaseEscape, r.Entities[s.fn].Name, r.TypeString(s.t))
		}
	}
}

func (r *Result) leaseInterfaces(t TypeID) []TypeID {
	var out []TypeID
	seen := map[TypeID]bool{}
	var walk func(TypeID)
	walk = func(t TypeID) {
		if t == 0 || t == TyPoison || seen[t] {
			return
		}
		seen[t] = true
		n := r.Types.Node(t)
		switch n.Kind {
		case KIface:
			out = append(out, t)
		case KRef:
			walk(n.Elem)
		case KNamed:
			walk(r.ffiStoredType(t))
			d := r.typeDecl(n.Ent)
			subst := instSubst(d.Params, n.Args)
			switch d.Form {
			case FormDefined:
				walk(r.Types.Subst(d.Underlying, subst))
			case FormRecord, FormResource:
				for _, f := range d.Fields {
					walk(r.Types.Subst(r.field(f).Type, subst))
				}
			case FormAdt:
				for _, v := range d.Variants {
					for _, p := range r.variant(v).Payload {
						walk(r.Types.Subst(p, subst))
					}
				}
			default:
				for _, a := range n.Args {
					walk(a)
				}
			}
		}
	}
	walk(t)
	return out
}
