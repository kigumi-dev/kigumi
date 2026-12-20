package vm

import (
	midir "kigumi/internal/compiler/mir/ir"
	"kigumi/internal/compiler/sem"
)

// Native keeps a direct array that was boxed as raw payload bytes in one object until code that does not know the
// element type reads it; the flag marks that state so copies and reads take the allocations native takes.
func (v *obj) isRawView() bool { return v != nil && v.k == kFixed && v.fixed().view.Load() }

func (m *Machine) markRawView(t sem.TypeID, v *obj) {
	d := m.deref(v)
	if d == nil || !m.r.DirectAgg(t) || m.r.CountedAgg(t) && d.k == kFixed {
		return
	}
	if elem, _, ok := m.r.FixedElem(t); ok {
		if d.k != kFixed {
			return
		}
		d.fixed().view.Store(true)
		for _, e := range d.fields {
			m.markRawView(elem, e)
		}
		return
	}
	switch d.k {
	case kRecord:
		for i, ft := range m.r.AggFields(t) {
			m.markRawView(ft, d.fields[i])
		}
	case kVariant:
		for i, pt := range m.r.AggPayload(t, d.ent) {
			m.markRawView(pt, d.fields[i])
		}
	}
}

func clearRawView(v *obj) {
	d := deref(v)
	if d == nil {
		return
	}
	switch d.k {
	case kFixed:
		d.fixed().view.Store(false)
		fallthrough
	case kRecord, kVariant:
		for _, e := range d.fields {
			clearRawView(e)
		}
	}
}

// The first element read of a raw array boxes the whole payload: a holder, its store and a box per element.
func (m *Machine) inflateView(f *midir.Func, in *midir.Inst, base *obj) {
	d := derefRaw(base)
	if !d.isRawView() || in != nil && f != nil && f.IsDirect(in.Args[0]) {
		return
	}
	d.fixed().view.Store(false)
	if m.opts.FaultInjectAt <= 0 {
		return
	}
	n := 0
	if d.isPacked() {
		r := d.fixed()
		for i := range r.raw {
			n += boxTicks(r.at(int64(i)))
		}
		n += 2 * min(1, len(r.raw))
	} else {
		n = leafTicks(d.fields) + 2*min(1, len(d.fields))
	}
	m.tick(n)
}
