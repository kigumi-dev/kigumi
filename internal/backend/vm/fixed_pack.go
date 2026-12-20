package vm

import "slices"

func packableElem(a *obj) (elem kind, nk int, ok bool) {
	first := deref(a.fields[0])
	if first.k != kInt && first.k != kFloat && first.k != kBool && first.k != kChar {
		return 0, 0, false
	}
	if first.k == kInt && is128(first.nkind()) {
		return 0, 0, false
	}
	elem, nk = first.k, first.nkind()
	for _, e := range a.fields {
		if e.k != elem || (elem != kBool && elem != kChar && e.nkind() != nk) {
			return 0, 0, false
		}
	}
	return elem, nk, true
}

func (m *Machine) pack(a *obj) *obj {
	if a.k != kFixed || a.isPacked() || len(a.fields) < packMin {
		return a
	}
	elem, nk, ok := packableElem(a)
	if !ok {
		return a
	}
	r := a.fixed()
	r.elem, r.nk = elem, nk
	r.owner = m
	r.raw = make([]int64, len(a.fields))
	for i, e := range a.fields {
		if elem == kBool {
			if e.b {
				r.raw[i] = 1
			}
			continue
		}
		r.raw[i] = e.i
	}
	items := a.fields
	a.fields = nil
	r.packed.Store(true)
	for _, e := range items {
		m.release(e)
	}
	m.chargeMemory(a)
	return a
}

func (m *Machine) copyPacked(v *obj) *obj {
	out := newObj(kFixed)
	r, src := out.fixed(), v.fixed()
	r.elem, r.nk, r.raw = src.elem, src.nk, slices.Clone(src.raw)
	r.packed.Store(true)
	r.view.Store(src.view.Load())
	r.owner = m
	out.i = v.i
	m.chargeMemory(out)
	return m.inheritLabel(v, out)
}

func (m *Machine) packedWithMut(a []*obj) *obj {
	base := derefRaw(a[0])
	if !base.isPacked() {
		return nil
	}
	r, i := base.fixed(), m.deref(a[1]).i
	if i < 0 || i >= int64(len(r.raw)) {
		return m.none()
	}
	cell := mkCell(r.at(i))
	defer func() {
		inner := cell.inner
		cell.inner = nil
		m.joinWrite(base, inner)
		if r.packed.Load() && r.store(i, inner) {
			m.release(inner)
			m.release(cell)
			return
		}
		base.expand(m.abortSite())
		base.fields[i] = inner
		m.release(cell)
	}()
	return m.some(m.callValueLent(a[2], []*obj{cell}))
}
