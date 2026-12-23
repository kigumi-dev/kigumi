package sem

import (
	"cmp"
	"slices"

	"kigumi/internal/compiler/syntax"
)

// taskConversion is a value of type from converted to interface iface in the body of owner.
type taskConversion struct {
	owner EntityID
	from  TypeID
	iface TypeID
	f     FileID
	n     syntax.NodeID
}

// taskImpl is a type a value of an interface may be: one converted to it, or a generic conversion's type under a
// binding some call makes; open when the bindings ran out before every type parameter was bound.
type taskImpl struct {
	t     TypeID
	conv  taskConversion
	bound bool
	open  bool
}

func (r *Result) noteTaskConversions(owner EntityID, f FileID, n syntax.NodeID, co Coercion) {
	from := co.From
	for _, st := range co.Steps {
		if st.Kind == CoExistential && r.Types.Kind(st.To) == KIface {
			r.taskConversions = append(r.taskConversions, taskConversion{r.bodyOwner(owner), from, st.To, f, n})
		}
		from = st.To
	}
}

// sortTaskConversions puts the conversions in source order, so the first implementer a note names does not depend on body order.
func (r *Result) sortTaskConversions() {
	if r.taskConvSorted == len(r.taskConversions) {
		return
	}
	slices.SortStableFunc(r.taskConversions, func(a, b taskConversion) int {
		switch {
		case a.f == b.f && a.n == b.n:
			return cmp.Or(cmp.Compare(r.TypeString(a.from), r.TypeString(b.from)), cmp.Compare(r.TypeString(a.iface), r.TypeString(b.iface)),
				cmp.Compare(a.from, b.from), cmp.Compare(a.iface, b.iface))
		case r.siteBefore(a.f, a.n, b.f, b.n):
			return -1
		}
		return 1
	})
	r.taskConvSorted = len(r.taskConversions)
}

func (r *Result) bodyOwner(e EntityID) EntityID {
	for e != 0 && r.Entities[e].Kind == EntClosure {
		e = r.Entities[e].Parent
	}
	return e
}

func (r *Result) ifaceImplementers(iface TypeID) []taskImpl {
	if out, ok := r.taskImplementers[iface]; ok {
		return out
	}
	r.sortTaskConversions()
	var out []taskImpl
	for _, cv := range r.taskConversions {
		if r.Types.Node(cv.iface).Ent != r.Types.Node(iface).Ent {
			continue
		}
		if cv.iface != iface && !r.OpenType(cv.iface) && !r.OpenType(iface) {
			continue
		}
		if !r.OpenType(cv.from) && !r.OpenType(cv.iface) {
			out = append(out, taskImpl{t: cv.from, conv: cv})
			continue
		}
		substs, cut := r.instSubsts(cv.owner, 4)
		for _, s := range substs {
			t := r.Types.Subst(cv.from, s)
			target := r.Types.Subst(cv.iface, s)
			if target != iface && !r.OpenType(target) && !r.OpenType(iface) {
				continue
			}
			out = append(out, taskImpl{t: t, conv: cv, bound: true, open: r.OpenType(t)})
		}
		if len(substs) == 0 || cut {
			out = append(out, taskImpl{t: cv.from, conv: cv, open: r.OpenType(cv.from)})
		}
	}
	if r.seal.witnesses != nil {
		if r.taskImplementers == nil {
			r.taskImplementers = map[TypeID][]taskImpl{}
		}
		r.taskImplementers[iface] = out
	}
	return out
}

// OpenType reports a type parameter (not a lifetime) or an inference variable in t, which some binding may make a Task.
func (r *Result) OpenType(t TypeID) bool {
	seen := map[TypeID]bool{}
	var walk func(TypeID) bool
	walk = func(t TypeID) bool {
		if t == 0 || t == TyPoison || seen[t] {
			return false
		}
		seen[t] = true
		n := r.Types.Node(t)
		if n.Kind == KVar || n.Kind == KParam && !r.typeParam(n.Ent).IsLifetime {
			return true
		}
		return walk(n.Elem) || slices.ContainsFunc(n.Args, walk)
	}
	return walk(t)
}
