package borrow

import "kigumi/internal/compiler/sem"

func (c *borrowCheck) typeHolds(t sem.TypeID, hit func(sem.TypeID) bool) bool {
	return c.walkTypes(t, hit, nil, false)
}

// pendingHolds is typeHolds that does not look into a fn type: calling it builds a Future, a value of it holds none.
func (c *borrowCheck) pendingHolds(t sem.TypeID, hit func(sem.TypeID) bool) bool {
	return c.walkTypes(t, hit, func(t sem.TypeID) bool { return c.p.R.Types.Kind(t) == sem.KFn }, false)
}

func (c *borrowCheck) valueHolds(t sem.TypeID, hit, stop func(sem.TypeID) bool) bool {
	return c.walkTypes(t, hit, stop, true)
}

func (c *borrowCheck) walkTypes(t sem.TypeID, hit, stop func(sem.TypeID) bool, stored bool) bool {
	seen := map[sem.TypeID]bool{}
	var walk func(sem.TypeID) bool
	walk = func(t sem.TypeID) bool {
		if t == 0 || seen[t] {
			return false
		}
		if len(seen) > 512 {
			return true
		}
		seen[t] = true
		if hit(t) {
			return true
		}
		if stop != nil && stop(t) {
			return false
		}
		n := c.p.R.Types.Node(t)
		if walk(n.Elem) {
			return true
		}
		var d *sem.TypeDeclInfo
		if n.Kind == sem.KNamed && c.p.R.Entity(n.Ent).Kind == sem.EntType {
			d = c.p.R.TypeDecl(n.Ent)
		}
		if !stored || d == nil || d.Form == sem.FormOpaque {
			for _, a := range n.Args {
				if walk(a) {
					return true
				}
			}
		}
		if d == nil {
			return false
		}
		for _, it := range c.declParts(t, n.Args, d) {
			if walk(it) {
				return true
			}
		}
		return false
	}
	return walk(t)
}

func (c *borrowCheck) declParts(t sem.TypeID, args []sem.TypeID, d *sem.TypeDeclInfo) []sem.TypeID {
	st := c.state
	if parts, ok := st.declParts[t]; ok {
		return parts
	}
	sub := map[sem.EntityID]sem.TypeID{}
	for i, p := range d.Params {
		if i < len(args) {
			sub[p] = args[i]
		}
	}
	R := c.p.R
	parts := []sem.TypeID{R.Types.Subst(d.Underlying, sub)}
	for _, f := range d.Fields {
		parts = append(parts, R.Types.Subst(R.Entity(f).Type, sub))
	}
	for _, v := range d.Variants {
		for _, pt := range R.Variant(v).Payload {
			parts = append(parts, R.Types.Subst(pt, sub))
		}
	}
	if st.declParts == nil {
		st.declParts = map[sem.TypeID][]sem.TypeID{}
	}
	st.declParts[t] = parts
	return parts
}
