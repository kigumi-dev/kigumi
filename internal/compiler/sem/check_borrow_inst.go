package sem

import (
	"slices"

	"kigumi/internal/compiler/syntax"
)

type deferredSite struct {
	n            syntax.NodeID
	site         instSite
	strict, call bool
}

type instSite struct {
	fn    EntityID
	own   int
	subst map[EntityID]TypeID
}

func (c *checker) noteInstSite(n syntax.NodeID, fn EntityID, own int, subst map[EntityID]TypeID) {
	if len(subst) == 0 {
		return
	}
	if c.instSites == nil {
		c.instSites = map[syntax.NodeID][]instSite{}
	}
	c.instSites[n] = append(c.instSites[n], instSite{fn, own, subst})
}

// At a call an anonymous borrow in a callback result is rejected as a type argument already.
func (r *Result) checkBorrowInst(f FileID, n syntax.NodeID, site instSite, strict, call bool) {
	if site.fn == 0 || r.Entities[site.fn].Kind != EntFn {
		return
	}
	info := r.Fn(site.fn)
	if strict {
		own := info.TypeParams[max(0, len(info.TypeParams)-site.own):]
		for _, p := range own {
			t, ok := site.subst[p]
			if !ok || r.typeParam(p).IsLifetime || r.Types.hasPoison(t) || !r.HoldsBorrow(t) || r.unusedTypeParam(site.fn, p) {
				continue
			}
			r.errBorrowArg(f, n, cBorrowTypeArg, borrowArg{host: site.fn, arg: t, param: p})
			return
		}
	}
	for _, cb := range r.callbacksOf(site.fn) {
		inst := r.Types.Subst(cb.fn, site.subst)
		res := r.Types.Node(inst).Elem
		if r.Types.hasPoison(inst) || !r.HoldsNamedBorrow(res) || call && r.HoldsBorrow(res) || r.tieAbsent(inst) {
			continue
		}
		for _, p := range cb.params {
			if t, ok := site.subst[p]; ok && !r.typeParam(p).IsLifetime && r.HoldsNamedBorrow(t) {
				r.errBorrowArg(f, n, cBorrowCallbackResult, borrowArg{host: site.fn, arg: t, param: p})
				return
			}
		}
	}
}

type callbackSig struct {
	fn     TypeID
	params []EntityID
}

// A body is checked once, and a signature erases which lent reference a callback's result keeps.
func (r *Result) callbacksOf(fn EntityID) []callbackSig {
	info := r.Fn(fn)
	if info.Body == 0 && !r.isRequirement(fn) {
		return nil
	}
	if out, ok := r.borrowArgs.callback[fn]; ok {
		return out
	}
	w := callbackWalk{r: r, seen: map[TypeID]bool{}}
	for _, p := range info.Params {
		w.walk(r.Entities[p].Type)
	}
	if info.SelfParam != 0 {
		w.walk(r.Entities[info.SelfParam].Type)
	}
	tt := r.Types
	for _, tp := range slices.Concat(info.TypeParams, info.RecvParams) {
		for _, c := range r.typeParam(tp).Constraints {
			switch c.Kind {
			case CFn, CFnMut, CFnOnce:
				w.walk(c.Type)
			case CIface:
				w.requirements(c.Type, tt.Param(tp))
			}
		}
	}
	out := w.out
	if r.borrowArgs.callback == nil {
		r.borrowArgs.callback = map[EntityID][]callbackSig{}
	}
	r.borrowArgs.callback[fn] = out
	return out
}

type callbackWalk struct {
	r    *Result
	seen map[TypeID]bool
	out  []callbackSig
}

type walkStep uint8

const (
	stepLeaf walkStep = iota
	stepFn
	stepNamed
	stepIface
)

// Every kind is listed so a new one must say whether a fn type can come out of it.
func stepOf(k TypeKind) walkStep {
	switch k {
	case KFn:
		return stepFn
	case KNamed:
		return stepNamed
	case KIface:
		return stepIface
	case KRef, KPtr, KPoison, KPrim, KUntyped, KParam, KVar, KClosure, KConst, KRtType:
		return stepLeaf
	}
	panic("unhandled type kind in callbackWalk")
}

func (w *callbackWalk) walk(t TypeID) {
	if t == 0 || w.seen[t] {
		return
	}
	w.seen[t] = true
	tt := w.r.Types
	n := tt.Node(t)
	switch stepOf(n.Kind) {
	case stepFn:
		if slices.ContainsFunc(n.Args, func(a TypeID) bool { return tt.Kind(a) == KRef }) {
			if ps := tt.Params(n.Elem); len(ps) > 0 {
				w.out = append(w.out, callbackSig{t, ps})
			}
		}
	case stepIface:
		w.requirements(t, t)
	case stepNamed:
		if w.r.Entities[n.Ent].Kind == EntType {
			w.r.declTypes(n, func(x TypeID) bool {
				w.walk(x)
				return true
			})
		}
	}
	w.walk(n.Elem)
	for _, a := range n.Args {
		w.walk(a)
	}
}

func (w *callbackWalk) requirements(iface, self TypeID) {
	tt := w.r.Types
	n := tt.Node(iface)
	if n.Kind != KIface {
		return
	}
	subst := w.r.ifaceInstSubst(iface, self)
	for _, req := range w.r.iface(n.Ent).Reqs {
		sig := tt.Node(tt.Subst(w.r.Fn(req).Sig, subst))
		for _, a := range sig.Args {
			w.walk(a)
		}
		w.walk(sig.Elem)
	}
}

func (r *Result) unusedTypeParam(fn, p EntityID) bool {
	info := r.Fn(fn)
	tt := r.Types
	if info.Body == 0 || slices.Contains(tt.Params(tt.Node(info.Sig).Elem), p) {
		return false
	}
	for _, tp := range slices.Concat(info.TypeParams, info.RecvParams) {
		for _, c := range r.typeParam(tp).Constraints {
			if c.Type != 0 && slices.Contains(tt.Params(c.Type), p) {
				return false
			}
		}
	}
	t := r.Tree(r.Entities[fn].File)
	for _, a := range slices.Concat(info.Params, []EntityID{info.SelfParam}) {
		if a == 0 || !slices.Contains(tt.Params(r.Entities[a].Type), p) {
			continue
		}
		if r.namesIdent(t, info.Body, r.Entities[a].Name) {
			return false
		}
	}
	return true
}

func (r *Result) namesIdent(t *syntax.Tree, n syntax.NodeID, name string) bool {
	if t.Kind(n) == syntax.Ident && t.View(n).Tok().Text() == name {
		return true
	}
	for ch := range t.View(n).Children() {
		if r.namesIdent(t, ch.ID(), name) {
			return true
		}
	}
	return false
}

func (c *checker) noteWitnessSites(n syntax.NodeID, t, iface TypeID) {
	res := c.r.conforms(t, iface, c.pkg)
	for i, w := range res.witnesses {
		if i < len(res.insts) && c.r.Fn(w).Body != 0 {
			c.noteInstSite(n, w, 0, res.insts[i])
		}
	}
}

func (r *Result) isRequirement(fn EntityID) bool {
	owner := r.Fn(fn).Owner
	return owner != 0 && r.Entities[owner].Kind == EntInterface
}
