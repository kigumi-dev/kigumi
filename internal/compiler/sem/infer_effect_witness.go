package sem

import (
	"slices"

	"kigumi/internal/compiler/syntax"
)

// WitnessReqKey names a `pure?` interface requirement read through one of
// a function's own type parameters for generic instantiation.
type WitnessReqKey struct {
	Param EntityID
	Req   EntityID
}

func (c *checker) deferToWitnessReq(param, req EntityID) {
	c.r.addCalledWitnessReq(c.fn, param, req)
}

func (r *Result) addCalledWitnessReq(fn, param, req EntityID) bool {
	info := r.Fn(fn)
	key := WitnessReqKey{Param: param, Req: req}
	if slices.Contains(info.CalledWitnessReqs, key) {
		return false
	}
	info.CalledWitnessReqs = append(info.CalledWitnessReqs, key)
	return true
}

// pendingWitnessCallback exists because reading CalledWitnessReqs mid-pass
// sees it empty when fn is checked after the call site, so this removes the
// order dependency instead of chasing every receiver shape.
type pendingWitnessCallback struct {
	owner  EntityID
	fn     EntityID
	node   syntax.NodeID
	file   FileID
	scoped bool
	passes []WitnessArg
	// subst maps the callee's type parameters to the call's type arguments.
	subst map[EntityID]TypeID
	lite  bool
}

func (c *checker) deferWitnessCallback(fn EntityID, node syntax.NodeID, passes []WitnessArg, subst map[EntityID]TypeID) {
	owner := c.fn
	if n := len(c.lambdas); n > 0 {
		owner = c.lambdas[n-1].ent
	}
	c.r.pendingWitnessCallbacks = append(c.r.pendingWitnessCallbacks, pendingWitnessCallback{
		owner: owner, fn: fn, node: node, file: c.f, scoped: c.allocDepth > 0, passes: passes, subst: subst,
	})
}

// deferInstantiation records a call to a generic that passes no witness, so the profiles can decide per instantiation what it copies.
func (c *checker) deferInstantiation(w witnessTask, subst map[EntityID]TypeID) {
	c.r.pendingWitnessCallbacks = append(c.r.pendingWitnessCallbacks, pendingWitnessCallback{
		owner: w.owner, fn: w.fn, node: w.node, file: c.f, scoped: w.scoped, subst: subst, lite: true,
	})
}

// siteOwner is the node whose body a call written now belongs to: the innermost closure, else the fn.
func (c *checker) siteOwner() EntityID {
	if n := len(c.lambdas); n > 0 {
		return c.lambdas[n-1].ent
	}
	return c.fn
}

func (r *Result) resolvePendingWitnessCallbacks() {
	pending := r.pendingWitnessCallbacks
	r.pendingWitnessCallbacks = nil
	r.recoverable.sites = append(r.recoverable.sites, pending...)
	for _, p := range pending {
		if !p.lite {
			r.witnessCallbackEdges(p)
		}
	}
}

// witnessCallbackEdges: a witness still forwarded from an outer type
// parameter (WitnessLocal) is not chased further and stays the conservative
// default of impure, like an interface value's dynamic dispatch.
func (r *Result) witnessCallbackEdges(p pendingWitnessCallback) {
	if bound := boundWitness(p.passes); bound != 0 && !r.boundAsValue(p) {
		r.addEdge(p.owner, EffectEdge{Kind: EdgeAlloc, Target: bound, Why: whyWitnessBind, Node: p.node, File: p.file, Scoped: p.scoped})
		if r.lendSites == nil {
			r.lendSites = map[lendSite]lendSite{}
		}
		r.lendSites[lendSite{p.file, p.node}] = lendSite{p.file, p.node}
	}
	info := r.Fn(p.fn)
	for _, key := range info.CalledWitnessReqs {
		i := slices.IndexFunc(info.Witnesses, func(w WitnessSlot) bool {
			return w.Param == key.Param && w.Req == key.Req
		})
		if i < 0 || i >= len(p.passes) {
			continue
		}
		mods := r.witnessArgMods(p.passes[i])
		r.addEdge(p.owner, EffectEdge{Kind: EdgeCallback, Mods: mods, Why: whyWitnessCallback, Node: p.node, File: p.file, Scoped: p.scoped})
		r.checkWitnessContract(p, p.passes[i], mods)
	}
}

// checkWitnessContract holds a call to a `pure` generic to the claim
// its own declaration makes: the witness resolved here must prove the same,
// however impure the calling frame is. An erasure site reports through its
// contract edge instead, and a forwarded witness stays the enclosing call's
// obligation.
func (r *Result) checkWitnessContract(p pendingWitnessCallback, pass WitnessArg, have Effects) {
	if pass.Ent == 0 || pass.Kind == WitnessLocal {
		return
	}
	switch r.tree(p.file).Kind(p.node) {
	case syntax.CallExpr, syntax.WsCallExpr:
	default:
		return
	}
	if r.Fn(p.fn).Declared&EffPure != 0 && have&EffPure == 0 {
		r.errAt(p.file, p.node, cImpureCallback, r.exprName(p.file, p.node))
	}
}

// addEdge appends straight to owner's edge list, after checkBodies has
// already copied it in from the checker's local slice (see checkFnBody).
func (r *Result) addEdge(owner EntityID, e EffectEdge) {
	if r.Entities[owner].Kind == EntClosure {
		info := r.closure(owner)
		info.Edges = append(info.Edges, e)
		return
	}
	info := r.Fn(owner)
	info.Edges = append(info.Edges, e)
}

// witnessArgMods checks a WitnessBind's own CalledWitnessReqs recursively:
// its declared purity only holds once those also resolve purely
// against the bound Args.
func (r *Result) witnessArgMods(arg WitnessArg) Effects {
	if arg.Ent == 0 || arg.Kind == WitnessLocal {
		return 0
	}
	mods := r.Fn(arg.Ent).Declared & EffPure
	if arg.Kind != WitnessBind {
		return mods
	}
	info := r.Fn(arg.Ent)
	for _, key := range info.CalledWitnessReqs {
		i := slices.IndexFunc(info.Witnesses, func(w WitnessSlot) bool {
			return w.Param == key.Param && w.Req == key.Req
		})
		if i < 0 || i >= len(arg.Args) {
			return 0
		}
		mods &= r.witnessArgMods(arg.Args[i])
	}
	return mods
}

// whyWitnessBind: handing a generic impl over as a witness binds its own witnesses into a closure.
const whyWitnessBind = 24

// whyWitnessCallback marks the callback edge of a call through a witness; the recoverable-only profile judges the impl at the site instead.
const whyWitnessCallback = 25

func boundWitness(passes []WitnessArg) EntityID {
	for _, a := range passes {
		if a.Kind == WitnessBind {
			return a.Ent
		}
	}
	return 0
}

// boundAsValue: a function value already pays for its bind (whyBind).
func (r *Result) boundAsValue(p pendingWitnessCallback) bool {
	for _, e := range r.edgesOf(p.owner) {
		if e.Kind == EdgeAlloc && e.Why == whyBind && e.Node == p.node && e.File == p.file {
			return true
		}
	}
	return false
}
