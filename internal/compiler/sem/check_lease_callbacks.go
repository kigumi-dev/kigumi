package sem

import "kigumi/internal/compiler/syntax"

type leaseCapture struct {
	f      FileID
	fn     EntityID
	callee syntax.NodeID
	args   []syntax.NodeID
}

func (c *checker) ffiLeaseCapture(fn EntityID, args []syntax.NodeID) {
	if _, ok := c.r.leaseCallbackIndex(fn); ok {
		c.r.leaseCaptures = append(c.r.leaseCaptures, leaseCapture{f: c.f, fn: fn, args: args})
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
			arg := c.t.Unparen(c.t.View(site.args[index]).ArgValue().ID())
			callbacks := c.knownCallTargets(arg)
			if typ := c.info.Types[arg]; r.Types.Kind(typ) == KClosure {
				callbacks = []EntityID{r.Types.Node(typ).Ent}
			}
			if ent := c.info.Defs[arg]; c.t.Kind(arg) == syntax.Lambda && ent != 0 {
				callbacks = []EntityID{ent}
			}
			for _, callback := range callbacks {
				c.inspectLeaseCallback(fn, callback)
			}
		}
	}
}

func (c *checker) inspectLeaseCallback(fn, callback EntityID) {
	e := c.r.Entities[callback]
	var params []EntityID
	var captures []Capture
	var body syntax.NodeID
	t := c.r.tree(e.File)
	switch e.Kind {
	case EntClosure:
		info := c.r.closure(callback)
		if info.IsMethodValue() {
			return
		}
		params, captures, body = info.Params, info.Captures, t.View(e.Node).AsLambda().Body().ID()
	case EntFn:
		info := c.r.Fn(callback)
		params, body = info.Params, info.Body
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
	w.walk(body)
}
