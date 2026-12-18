package sem

import "kigumi/internal/compiler/syntax"

func (w *leaseWalk) captureDefs(n syntax.NodeID) {
	if ent := w.c.info.Defs[n]; ent != 0 {
		w.captured[ent] = true
	}
	for child := range w.c.t.View(n).Children() {
		w.captureDefs(child.ID())
	}
}

func (w *leaseWalk) captureSharedDefs(n syntax.NodeID) {
	if ent := w.c.info.Defs[n]; ent != 0 && w.sharedStorage(w.c.r.Entities[ent].Type, map[TypeID]bool{}) {
		w.captured[ent] = true
	}
	for child := range w.c.t.View(n).Children() {
		w.captureSharedDefs(child.ID())
	}
}

func (w *leaseWalk) captureCallback(n syntax.NodeID) {
	t := w.c.info.Types[n]
	if w.c.r.Types.Kind(t) != KClosure {
		return
	}
	ent := w.c.r.Types.Node(t).Ent
	e := w.c.r.Entities[ent]
	info := w.c.r.closure(ent)
	if info.IsMethodValue() {
		return
	}
	changed := false
	for _, p := range info.Params {
		typ := w.c.r.Entities[p].Type
		if w.c.r.Types.Kind(typ) == KRef || w.sharedStorage(typ, map[TypeID]bool{}) {
			changed = !w.captured[p] || changed
			w.captured[p] = true
		}
	}
	if changed && w.c.t.Kind(n) != syntax.Lambda && e.File == w.c.f {
		w.walk(w.c.t.View(e.Node).AsLambda().Body().ID())
	}
}

func (w *leaseWalk) sharedStorage(t TypeID, seen map[TypeID]bool) bool {
	if t == 0 || seen[t] {
		return false
	}
	seen[t] = true
	n := w.c.r.Types.Node(t)
	if n.Kind == KRef {
		return true
	}
	if n.Kind != KNamed {
		return false
	}
	r := w.c.r
	if r.isTaskEscapeContainer(n.Ent) {
		return true
	}
	if _, elems, ok := r.containerShape(t); ok {
		for _, elem := range elems {
			if w.sharedStorage(elem, seen) {
				return true
			}
		}
	}
	d := r.typeDecl(n.Ent)
	subst := instSubst(d.Params, n.Args)
	if d.Form == FormDefined {
		return w.sharedStorage(r.Types.Subst(d.Underlying, subst), seen)
	}
	for _, f := range d.Fields {
		if w.sharedStorage(r.Types.Subst(r.field(f).Type, subst), seen) {
			return true
		}
	}
	for _, v := range d.Variants {
		for _, payload := range r.variant(v).Payload {
			if w.sharedStorage(r.Types.Subst(payload, subst), seen) {
				return true
			}
		}
	}
	return false
}
