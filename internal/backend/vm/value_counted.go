package vm

import "kigumi/internal/compiler/sem"

// countedPayloads names, for a counted Option or Result variant, the payload types; nil for any other value.
func (m *Machine) countedPayloads(t sem.TypeID, v *obj) []sem.TypeID {
	if v == nil || v.k != kVariant || !m.r.CountedAgg(t) {
		return nil
	}
	pts := m.r.AggPayload(t, v.ent)
	if len(pts) != len(v.fields) {
		return nil
	}
	return pts
}

// crossCopy copies the shell of a counted value and retains its references, the way native's frame copy shares them.
func (m *Machine) crossCopy(t sem.TypeID, v *obj) *obj {
	d := m.deref(v)
	if elem, ok := m.countedArray(t, d); ok {
		return m.crossCopyArray(elem, d)
	}
	pts := m.countedPayloads(t, d)
	if pts == nil {
		return m.copy(v)
	}
	c := mkVariant(d.ent, d.fields)
	for i, pt := range pts {
		switch {
		case m.r.CountedSlot(pt):
			c.fields[i] = retain(c.fields[i])
		case m.r.CountedAgg(pt):
			c.fields[i] = m.crossCopy(pt, c.fields[i])
		default:
			c.fields[i] = m.copy(c.fields[i])
		}
	}
	m.chargeMemory(c)
	if m.opts.SecretSan {
		m.mergeLabel(c, m.chainLabel(v))
	}
	return c
}

// crossTicks counts native's allocations boxing v: a counted value's references go into the box as they are.
func (m *Machine) crossTicks(t sem.TypeID, v *obj) int {
	d := m.deref(v)
	if elem, ok := m.countedArray(t, d); ok {
		n := 1
		for _, e := range d.fields {
			if m.r.CountedAgg(elem) {
				n += m.crossTicks(elem, e)
			}
		}
		return n
	}
	pts := m.countedPayloads(t, d)
	if pts == nil {
		return boxTicks(v)
	}
	n := 2
	for i, pt := range pts {
		switch {
		case m.r.CountedSlot(pt):
		case m.r.CountedAgg(pt):
			n += m.crossTicks(pt, d.fields[i])
		default:
			n += boxTicks(d.fields[i])
		}
	}
	return n
}

// countedArray reports a direct [T; N] whose native box holds its references as a val array.
func (m *Machine) countedArray(t sem.TypeID, v *obj) (sem.TypeID, bool) {
	elem, _, ok := m.r.FixedElem(t)
	if !ok || v == nil || v.k != kFixed || !m.r.CountedAgg(t) || v.isPacked() {
		return 0, false
	}
	return elem, true
}

func (m *Machine) crossCopyArray(elem sem.TypeID, d *obj) *obj {
	items := make([]*obj, len(d.fields))
	for i, e := range d.fields {
		if m.r.CountedAgg(elem) {
			items[i] = m.crossCopy(elem, e)
		} else {
			items[i] = retain(e)
		}
	}
	c := mkFixed(items)
	m.chargeMemory(c)
	if m.opts.SecretSan {
		m.mergeLabel(c, m.chainLabel(d))
	}
	return c
}

// copyInline copies a value in an inline slot: no shell of its own, each reference copied as rt_copy does.
func (m *Machine) copyInline(t sem.TypeID, v *obj) (*obj, bool) {
	d := m.deref(v)
	if d == nil || !m.r.CountedAgg(t) {
		if m.r.DirectAgg(t) {
			return m.copy(v), true
		}
		return copier{m, false}.value(v)
	}
	var slots []sem.TypeID
	var out *obj
	switch elem, _, ok := m.r.FixedElem(t); {
	case ok && d.k == kFixed && !d.isPacked():
		slots = make([]sem.TypeID, len(d.fields))
		for i := range slots {
			slots[i] = elem
		}
		out = mkFixed(d.fields)
	case d.k == kVariant:
		slots = m.r.AggPayload(t, d.ent)
		out = mkVariant(d.ent, d.fields)
	default:
		return copier{m, false}.value(v)
	}
	if len(slots) != len(out.fields) {
		m.discardShell(out)
		return copier{m, false}.value(v)
	}
	for i, st := range slots {
		c, ok := m.copyInline(st, d.fields[i])
		if !ok {
			for _, f := range out.fields[:i] {
				m.release(f)
			}
			m.discardShell(out)
			return nil, false
		}
		out.fields[i] = c
	}
	m.chargeMemory(out)
	return m.inheritLabel(d, out), true
}

// discardShell frees an aggregate shell whose untouched fields are still
// shallow aliases (so a normal release would double-release them). Any copied
// fields must have been released by the caller first.
func (m *Machine) discardShell(v *obj) {
	if m.opts.SecretSan {
		m.clearLabel(v)
	}
	m.unchargeMemory(v)
	v.fields = nil
	dropExtension(v)
	tracked := v.live
	*v = obj{k: kFree}
	if liveTrack.Load() {
		liveDropped(tracked)
	}
}
