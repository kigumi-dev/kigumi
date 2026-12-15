package sem

import (
	"slices"

	"kigumi/internal/compiler/syntax"
)

type opaqueCall struct {
	f FileID
	n syntax.NodeID
}

type holderSite struct {
	f    FileID
	fn   EntityID
	n    syntax.NodeID
	site instSite
}

// holderState: a generic body is checked once, so a reference handed to a call through a fn value next to a
// by-value argument that names a type parameter is judged where the parameter's type argument is known.
type holderState struct {
	direct map[EntityID]map[EntityID]opaqueCall
	sites  []holderSite
}

func (r *Result) noteOpaqueHolders(f FileID, fn EntityID, n syntax.NodeID, args []TypeID) {
	tt := r.Types
	if fn == 0 || r.Entities[fn].Kind != EntFn || !slices.ContainsFunc(args, func(t TypeID) bool { return tt.Kind(t) == KRef }) {
		return
	}
	for _, a := range args {
		if tt.Kind(a) == KRef || a == TyPoison {
			continue
		}
		for _, p := range tt.Params(a) {
			if r.ownTypeParam(fn, p) {
				r.holders.add(fn, p, opaqueCall{f, n})
			}
		}
	}
}

func (h *holderState) add(fn, p EntityID, call opaqueCall) bool {
	if _, ok := h.direct[fn][p]; ok {
		return false
	}
	if h.direct == nil {
		h.direct = map[EntityID]map[EntityID]opaqueCall{}
	}
	if h.direct[fn] == nil {
		h.direct[fn] = map[EntityID]opaqueCall{}
	}
	h.direct[fn][p] = call
	return true
}

func (r *Result) noteHolderSite(f FileID, fn EntityID, n syntax.NodeID, site instSite) {
	if len(site.subst) > 0 {
		r.holders.sites = append(r.holders.sites, holderSite{f, fn, n, site})
	}
}

func (r *Result) ownTypeParam(fn, p EntityID) bool {
	if fn == 0 || r.Entities[fn].Kind != EntFn || r.typeParam(p).IsLifetime {
		return false
	}
	info := r.Fn(fn)
	return slices.Contains(info.TypeParams, p) || slices.Contains(info.RecvParams, p)
}

// checkOpaqueHolders runs after every body: a generic that forwards its own parameter to such a callee takes the
// obligation on, and each concrete type argument that can keep a store is rejected at its site.
func (r *Result) checkOpaqueHolders() {
	h := &r.holders
	for grown := true; grown; {
		grown = false
		for _, s := range h.sites {
			for p, call := range h.direct[s.site.fn] {
				for _, q := range r.Types.Params(s.site.subst[p]) {
					if r.ownTypeParam(s.fn, q) && h.add(s.fn, q, call) {
						grown = true
					}
				}
			}
		}
	}
	for _, s := range h.sites {
		params := make([]EntityID, 0, len(h.direct[s.site.fn]))
		for p := range h.direct[s.site.fn] {
			params = append(params, p)
		}
		slices.Sort(params)
		for _, p := range params {
			t := s.site.subst[p]
			if t == 0 || r.Types.hasPoison(t) || r.HoldsBorrow(t) || !r.HoldsStore(t) {
				continue
			}
			call := h.direct[s.site.fn][p]
			d, ok := r.diagAt(s.f, s.n, cBorrowOpaqueHolder, r.Entities[p].Name, r.Entities[s.site.fn].Name, t)
			if ok {
				r.emitDiag(s.f, d.WithNote(r.loc(call.f, r.Files[call.f].span(call.n)), "the reference is handed to this call"))
			}
		}
	}
}

func (c *checker) noteOpaqueArgs(n syntax.NodeID) {
	args := c.callArgs[n]
	types := make([]TypeID, len(args))
	for i, a := range args {
		types[i] = c.vars.resolve(c.info.Types[a])
		if c.r.Types.Kind(types[i]) == KRef && c.lentFromCaller(a) {
			types[i] = TyPoison
		}
	}
	c.r.noteOpaqueHolders(c.f, c.fn, n, types)
}

// lentFromCaller reports a reference argument that reaches through a reference parameter: its referent outlives this
// body, and the caller follows where the body keeps it.
func (c *checker) lentFromCaller(a syntax.NodeID) bool {
	a = c.t.Unparen(a)
	if c.t.Kind(a) == syntax.BorrowExpr {
		a = c.t.View(a).AsBorrow().Operand().ID()
	}
	root := c.rootOf(a)
	if root == 0 || c.r.Entities[root].Kind != EntParam {
		return false
	}
	return c.r.Types.Kind(c.r.Entities[root].Type) == KRef
}
