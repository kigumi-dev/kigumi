package vm

import (
	midir "kigumi/internal/compiler/mir/ir"
	opdef "kigumi/internal/compiler/mir/ops"
	"kigumi/internal/compiler/sem"
)

// callPlanned runs an OpCall through its cached plan; a call with no plan resolves in callEntity each time.
func (m *Machine) callPlanned(in *midir.Inst, ic *instCode, args []*obj) *obj {
	p := m.planFor(in, ic)
	switch p.kind {
	case planHost:
		r := m.callPrim(p.ent, p.key, p.host, args)
		if p.lowered {
			m.releaseOwned(p.ent, args)
		}
		return r
	case planStd:
		return m.callPrim(p.ent, p.key, nil, args)
	}
	return m.callEntity(in, args)
}

// callEntity runs a named callee: a lowered body, a std primitive, or an
// interface requirement dispatched on the receiver's dynamic type.
func (m *Machine) callEntity(in *midir.Inst, args []*obj) *obj {
	ent := in.Ent
	e := m.r.Entity(ent)
	if e.Kind == sem.EntFn {
		info := m.r.Fn(ent)
		if m.isForeign(ent) {
			panic(&Unsupported{What: "foreign function " + e.Name, Site: m.abortSite()})
		}
		if m.r.Entity(e.Parent).Kind == sem.EntInterface {
			return m.callMethod(args[0], e.Name, args[1:], info.Recv)
		}
	}
	f, lowered := m.lowered(ent)
	if e.Kind == sem.EntFn && e.Flags&sem.EfStd != 0 {
		key := m.stdKey(ent)
		if m.opts.Sandbox && hostEffect(key) {
			m.abort("`" + key + "` is not available at compile time")
		}
		if h, ok := m.hostFor(in.Prov, key); ok && m.hostWins(key, lowered) {
			r := m.callPrim(ent, key, h, args)
			if lowered {
				m.releaseOwned(ent, args)
			}
			return r
		}
	}
	if lowered {
		return m.call(f, args)
	}
	return m.callPrim(ent, m.stdKey(ent), nil, args)
}

// isForeign reports a C-ABI or naked function: native-only, so the VM traps when one is called.
func (m *Machine) isForeign(ent sem.EntityID) bool {
	if m.r.Entity(ent).Kind != sem.EntFn {
		return false
	}
	info := m.r.Fn(ent)
	return info.Abi != "" || info.Naked
}

// releaseOwned drops what the lowered body would have consumed.
func (m *Machine) releaseOwned(fn sem.EntityID, args []*obj) {
	for i, a := range args {
		if !m.p.ParamLent(fn, i) {
			m.release(a)
		}
	}
}

// stdKey names a bodiless std function the way the runtime's table does.
func (m *Machine) stdKey(fn sem.EntityID) string { return opdef.StdKey(m.r, fn, true) }

// closure builds a function value from a lowered body and its captures, or a std primitive by key;
// a witness bound to a std function (rt_std_bind) lets the host accelerator win over a body, as callEntity does.
func (m *Machine) closure(in *midir.Inst, ic *instCode, caps []*obj) *obj {
	c := newObj(kClosure)
	cl := c.clo()
	c.async = in.Async
	for _, x := range caps {
		retain(x)
	}
	cl.env = mkArray(caps)
	p := m.closurePlanFor(in, ic, len(caps))
	if cl.req = p.req; cl.req != nil {
		return c
	}
	if p.deny != "" {
		m.abort(p.deny)
	}
	if p.useLowered {
		cl.fn = p.f
		c.bind = midir.BoundTrails(in.Op)
	} else {
		cl.stdKey, c.ent, cl.prov, cl.lent, cl.dyn = p.key, in.Ent, in.Prov, p.lent, p.dyn
	}
	return c
}

// callValue is rt_callv: the caller hands its arguments over.
func (m *Machine) callValue(fv *obj, args []*obj) *obj {
	fv = m.deref(fv)
	if fv.k == kOpaque && fv.opaqueOp() == "Ptr" {
		panic(&Unsupported{What: "calling a C function pointer"})
	}
	if fv.k != kClosure {
		m.abort("value is not callable")
	}
	if fv.creq() != nil {
		return m.callRequirementValue(fv, args)
	}
	if fv.async {
		return m.asyncValueCall(fv, args)
	}
	if fv.cstd() != "" && m.isForeign(fv.ent) {
		panic(&Unsupported{What: "foreign function " + m.r.Entity(fv.ent).Name, Site: m.abortSite()})
	}
	if fv.cstd() != "" {
		return m.callStdValue(fv, args)
	}
	r := m.invoke(fv.cfn(), fv.cenv(), fv.bind, args)
	m.resultTick(r, args)
	return r
}

// asyncValueCall is rt_callv on an async fn/method value: it builds the lazy Future a direct call does, with a closure of
// its own (fv is lent); the args, dedicated to this call, move into the Future.
func (m *Machine) asyncValueCall(fv *obj, args []*obj) *obj {
	m.allocHeader()
	raw := newObj(kClosure)
	rc, src := raw.clo(), fv.clo()
	rc.fn, rc.stdKey, rc.lent, rc.prov, rc.dyn = src.fn, src.stdKey, src.lent, src.prov, src.dyn
	raw.ent, raw.bind = fv.ent, fv.bind
	rc.env = retain(src.env)
	m.takeReferents(fv, args)
	return mkOpaque("Future", &future{fn: raw, args: args})
}

// takeReferents swaps each `&mut` cell the caller lends and takes back at once for its referent, and cuts an existential
// view's link to such a cell, as a direct call lends the place.
func (m *Machine) takeReferents(fv *obj, args []*obj) {
	if fv.cfn() == nil {
		return
	}
	off := midir.ArgParam(fv.bind, envLen(fv), 0)
	refs := m.p.ReferentParams(fv.cfn())
	for i, a := range args {
		switch {
		case off+i >= len(refs) || !refs[off+i] || a == nil:
		case a.k == kCell:
			args[i] = retain(a.inner)
			m.release(a)
		case a.k == kBox && a.b:
			a.fields = nil
		}
	}
}
