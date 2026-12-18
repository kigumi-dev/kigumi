package sem

import (
	"maps"
	"slices"

	"kigumi/internal/compiler/syntax"
)

type leaseCapture struct {
	f      FileID
	caller EntityID
	fn     EntityID
	callee syntax.NodeID
	args   []syntax.NodeID
}

type leaseCall struct {
	f      FileID
	caller EntityID
	fn     EntityID
	node   syntax.NodeID
	args   []syntax.NodeID
}

func (c *checker) ffiLeaseCapture(fn EntityID, args []syntax.NodeID) {
	if _, ok := c.r.leaseCallbackIndex(fn); ok {
		c.r.leaseCaptures = append(c.r.leaseCaptures, leaseCapture{f: c.f, caller: c.fn, fn: fn, args: args})
	}
}

func (r *Result) checkLeaseCaptures() {
	for _, site := range r.leaseCaptures {
		c := &checker{r: r, f: site.f, t: r.tree(site.f), info: &r.Files[site.f]}
		targets := []EntityID{site.fn}
		if site.fn == 0 {
			targets = c.knownCallTargets(site.callee)
		}
		for _, fn := range targets {
			if r.Entities[fn].Kind != EntFn {
				continue
			}
			index, ok := r.leaseCallbackIndex(fn)
			if !ok || len(site.args) <= index {
				continue
			}
			arg := c.t.View(site.args[index]).ArgValue().ID()
			r.inspectLeaseArgument(c, site.caller, arg, fn)
		}
	}
	r.propagateLeaseForward()
}

// inspectLeaseArgument checks a callback value at a lease call or a helper
// call. A helper parameter is recorded and inspected at its call sites.
func (r *Result) inspectLeaseArgument(c *checker, caller EntityID, arg syntax.NodeID, leaseFn EntityID) bool {
	if arg == 0 {
		return false
	}
	arg = c.t.Unparen(c.t.View(arg).ArgValue().ID())
	ent := c.info.Uses[arg]
	for alias := r.leaseAlias[ent]; alias != 0 && alias != ent; alias = r.leaseAlias[alias] {
		ent = alias
	}
	if ent != 0 && r.Entities[ent].Kind == EntParam {
		if owner := r.Entities[ent].Parent; owner != 0 {
			return r.addLeaseForward(owner, ent, leaseFn)
		}
	}
	callbacks := c.knownCallTargets(arg)
	if typ := c.info.Types[arg]; r.Types.Kind(typ) == KClosure {
		callbacks = []EntityID{r.Types.Node(typ).Ent}
	}
	if ent := c.info.Defs[arg]; c.t.Kind(arg) == syntax.Lambda && ent != 0 {
		callbacks = []EntityID{ent}
	}
	if call, ok := c.info.Calls[arg]; ok && call.Kind == CallMethodValue && call.Callee != 0 {
		if call.Witness != 0 {
			return r.addLeaseWitnessForward(call.Witness, leaseFn)
		}
		if r.Types.Kind(c.info.Types[arg]) != KClosure {
			callbacks = append(callbacks, call.Callee)
		}
	}
	for _, callback := range callbacks {
		c.inspectLeaseCallback(leaseFn, callback)
	}
	return false
}

func (r *Result) addLeaseWitnessForward(local, leaseFn EntityID) bool {
	if local == 0 || leaseFn == 0 {
		return false
	}
	owner := r.Entities[local].Parent
	if owner == 0 {
		return false
	}
	if r.leaseWitnessForward == nil {
		r.leaseWitnessForward = map[EntityID]map[EntityID]map[EntityID]bool{}
	}
	if r.leaseWitnessForward[owner] == nil {
		r.leaseWitnessForward[owner] = map[EntityID]map[EntityID]bool{}
	}
	if r.leaseWitnessForward[owner][local] == nil {
		r.leaseWitnessForward[owner][local] = map[EntityID]bool{}
	}
	if r.leaseWitnessForward[owner][local][leaseFn] {
		return false
	}
	r.leaseWitnessForward[owner][local][leaseFn] = true
	return true
}

func (c *checker) recordLeaseAlias(init syntax.NodeID, local EntityID) {
	if local == 0 {
		return
	}
	init = c.t.Unparen(init)
	if c.t.Kind(init) != syntax.Ident {
		return
	}
	ent := c.info.Uses[init]
	for alias := c.r.leaseAlias[ent]; alias != 0 && alias != ent; alias = c.r.leaseAlias[alias] {
		ent = alias
	}
	if ent == 0 || ent == local {
		return
	}
	switch c.r.Entities[ent].Kind {
	case EntParam, EntLocal:
		if c.r.leaseAlias == nil {
			c.r.leaseAlias = map[EntityID]EntityID{}
		}
		c.r.leaseAlias[local] = ent
	}
}

func (r *Result) addLeaseForward(caller, param, leaseFn EntityID) bool {
	if caller == 0 || param == 0 || leaseFn == 0 {
		return false
	}
	if r.leaseForward == nil {
		r.leaseForward = map[EntityID]map[EntityID]map[EntityID]bool{}
	}
	if r.leaseForward[caller] == nil {
		r.leaseForward[caller] = map[EntityID]map[EntityID]bool{}
	}
	if r.leaseForward[caller][param] == nil {
		r.leaseForward[caller][param] = map[EntityID]bool{}
	}
	if r.leaseForward[caller][param][leaseFn] {
		return false
	}
	r.leaseForward[caller][param][leaseFn] = true
	return true
}

func (r *Result) leaseHelper(fn EntityID) (params []EntityID, body syntax.NodeID, ok bool) {
	if fn == 0 || fn >= EntityID(len(r.Entities)) {
		return nil, 0, false
	}
	e := r.Entities[fn]
	switch e.Kind {
	case EntFn:
		info := r.Fn(fn)
		if info.Body == 0 {
			return nil, 0, false
		}
		return info.Params, info.Body, true
	case EntClosure:
		if e.File == 0 || e.Node == 0 {
			return nil, 0, false
		}
		t := r.tree(e.File)
		if t.Kind(e.Node) != syntax.Lambda {
			return nil, 0, false
		}
		info := r.closure(fn)
		return info.Params, t.View(e.Node).AsLambda().Body().ID(), true
	}
	return nil, 0, false
}

func (c *checker) noteLeaseCall(n syntax.NodeID, fn EntityID, args []syntax.NodeID, plan *CallPlan) {
	if _, _, ok := c.r.leaseHelper(fn); !ok {
		return
	}
	placed := args
	if plan != nil {
		placed = plan.placed()
	}
	if len(placed) == 0 {
		return
	}
	callable := c.r.Entities[fn].Kind == EntFn && len(c.r.Fn(fn).Witnesses) > 0
	for _, a := range placed {
		if !callable && c.leaseCallableArg(a) {
			callable = true
		}
	}
	if !callable {
		return
	}
	out := slices.Clone(placed)
	c.r.leaseCalls = append(c.r.leaseCalls, leaseCall{f: c.f, caller: c.fn, fn: fn, node: n, args: out})
}

func (c *checker) leaseCallableArg(n syntax.NodeID) bool {
	if n == 0 {
		return false
	}
	n = c.t.View(n).ArgValue().ID()
	if n == 0 {
		return false
	}
	typ := c.vars.resolve(c.info.Types[n])
	switch c.r.Types.Kind(typ) {
	case KFn, KClosure:
		return true
	case KParam:
		return c.r.fnShapeOf(typ) != 0
	}
	return false
}

func (r *Result) propagateLeaseForward() {
	for changed := true; changed; {
		changed = false
		fns := slices.Sorted(maps.Keys(r.leaseForward))
		for _, fn := range fns {
			needs := r.leaseForward[fn]
			params, _, ok := r.leaseHelper(fn)
			if len(needs) == 0 || !ok {
				continue
			}
			for _, call := range r.leaseCalls {
				if call.fn != fn {
					continue
				}
				c := &checker{r: r, f: call.f, t: r.tree(call.f), info: &r.Files[call.f]}
				for i, param := range params {
					if i >= len(call.args) {
						break
					}
					leases := needs[param]
					if len(leases) == 0 {
						continue
					}
					for _, leaseFn := range slices.Sorted(maps.Keys(leases)) {
						if r.inspectLeaseArgument(c, call.caller, call.args[i], leaseFn) {
							changed = true
						}
					}
				}
			}
		}
		for _, fn := range slices.Sorted(maps.Keys(r.leaseWitnessForward)) {
			slots := r.leaseWitnessForward[fn]
			if len(slots) == 0 || r.Entities[fn].Kind != EntFn {
				continue
			}
			info := r.Fn(fn)
			for _, call := range r.leaseCalls {
				if call.fn != fn {
					continue
				}
				callInfo := r.Files[call.f].Calls[call.node]
				for local, leases := range slots {
					slot := slices.IndexFunc(info.Witnesses, func(w WitnessSlot) bool { return w.Local == local })
					if slot < 0 || slot >= len(callInfo.Passes) {
						continue
					}
					pass := callInfo.Passes[slot]
					for _, leaseFn := range slices.Sorted(maps.Keys(leases)) {
						switch pass.Kind {
						case WitnessFn, WitnessBind:
							if pass.Ent != 0 {
								c := &checker{r: r, f: call.f, t: r.tree(call.f), info: &r.Files[call.f]}
								c.inspectLeaseCallback(leaseFn, pass.Ent)
							}
						case WitnessLocal:
							if r.addLeaseWitnessForward(pass.Ent, leaseFn) {
								changed = true
							}
						}
					}
				}
			}
		}
	}
}

func (c *checker) inspectLeaseCallback(fn, callback EntityID) {
	e := c.r.Entities[callback]
	var params []EntityID
	var captures []Capture
	var body syntax.NodeID
	var self EntityID
	t := c.r.tree(e.File)
	switch e.Kind {
	case EntClosure:
		info := c.r.closure(callback)
		if info.IsMethodValue() {
			method := c.r.Fn(info.Method)
			if method.Body == 0 {
				return
			}
			nested := *c
			me := c.r.Entities[info.Method]
			nested.f, nested.t, nested.info = me.File, c.r.tree(me.File), &c.r.Files[me.File]
			w := &leaseWalk{c: &nested, fn: c.r.Entities[fn].Name, captured: map[EntityID]bool{}, tainted: map[EntityID]bool{}}
			if method.SelfParam != 0 {
				w.captured[method.SelfParam] = true
			}
			if len(method.Params) > 0 {
				w.tainted[method.Params[0]] = true
			}
			w.walk(method.Body)
			return
		}
		params, captures, body = info.Params, info.Captures, t.View(e.Node).AsLambda().Body().ID()
	case EntFn:
		info := c.r.Fn(callback)
		params, body, self = info.Params, info.Body, info.SelfParam
	default:
		return
	}
	if len(params) == 0 || body == 0 {
		return
	}
	nested := *c
	nested.f, nested.t, nested.info = e.File, t, &c.r.Files[e.File]
	w := &leaseWalk{c: &nested, fn: c.r.Entities[fn].Name, captured: map[EntityID]bool{}, tainted: map[EntityID]bool{params[0]: true}}
	for _, cap := range captures {
		w.captured[cap.Local] = true
	}
	if self != 0 {
		w.captured[self] = true
	}
	w.walk(body)
}
