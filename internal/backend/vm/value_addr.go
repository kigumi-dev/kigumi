package vm

import (
	"sync/atomic"

	midir "kigumi/internal/compiler/mir/ir"
)

func (m *Machine) ownRoot(fr *frame, l midir.LocalID) {
	if fr.f.IsDirect(l) && !fr.f.IsAddr(l) && !fr.f.Locals[l].Borrowed {
		fr.locals[l] = m.ownDirect(fr, l, fr.locals[l])
	}
}

// A plain local sharing the element would see writes through the view.
func (m *Machine) ownSlot(container *obj, i int, v *obj) *obj {
	if v == nil || atomic.LoadInt32(&v.rc) <= 1 {
		return v
	}
	c := deref(container)
	if c.k == kBox {
		c = c.inner
	}
	if i < 0 || i >= len(c.fields) || c.fields[i] != v {
		return v
	}
	own := m.copy(v)
	c.fields[i] = own
	m.release(v)
	return own
}

// A local held by address owns no count.
func lent(v *obj) *obj {
	if v != nil && atomic.LoadInt32(&v.rc) > 0 {
		atomic.AddInt32(&v.rc, -1)
	}
	return v
}

func (m *Machine) overwrite(dst, src *obj) {
	dst, src = deref(dst), deref(src)
	if dst == src {
		return
	}
	if dst.isPacked() && src.isPacked() {
		copy(dst.fixed().raw, src.fixed().raw)
		return
	}
	if dst.isPacked() || src.isPacked() {
		dst.expand(m.abortSite())
		src.expand(m.abortSite())
	}
	for i, f := range src.fields {
		old := dst.fields[i]
		if old.k == f.k && (f.k == kRecord || f.k == kFixed) && m.writableInside(old) {
			m.overwrite(old, f)
			continue
		}
		dst.fields[i] = m.copy(f)
		m.release(old)
	}
}

// detached gives a plain local its own copy of an aggregate read through an address, which a later write through that
// address would otherwise reach.
func (m *Machine) detached(f *midir.Func, base midir.LocalID, v *obj) *obj {
	if !f.IsAddr(base) || v == nil || v.k != kRecord && v.k != kFixed {
		return v
	}
	c := m.copy(v)
	m.chargeMemory(c)
	m.release(v)
	return c
}

func elementRead(name string) bool { return name == "iter.at" }
