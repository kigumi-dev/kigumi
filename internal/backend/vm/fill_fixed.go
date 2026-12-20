package vm

func (m *Machine) fillFixed(key string, value *obj, n int64) *obj {
	if m.inlineResultCopy(key) {
		if out := m.fillPacked(value, n); out != nil {
			return out
		}
		out := mkFixed(nil)
		for range n {
			out.fields = append(out.fields, m.copiedResult(key, value))
		}
		m.chargeMemory(out)
		return out
	}
	b := m.startFixed(n)
	defer b.release()
	for range n {
		b.add(m.copiedResult(key, value))
	}
	return m.pack(b.finish())
}

// fillPacked builds a long scalar run straight into the packed form, with no object per element.
func (m *Machine) fillPacked(value *obj, n int64) *obj {
	v := m.deref(value)
	if n < int64(packMin) || uint64(n) > maxVMAlloc/8 {
		return nil
	}
	if v.k != kInt && v.k != kFloat && v.k != kBool && v.k != kChar || v.k == kInt && is128(v.nkind()) {
		return nil
	}
	m.reserveMemory(uint64(n) * 8)
	out := newObj(kFixed)
	r := out.fixed()
	r.elem, r.nk = v.k, v.nkind()
	r.owner = m
	w := v.i
	if v.k == kBool {
		w = 0
		if v.b {
			w = 1
		}
	}
	r.raw = make([]int64, n)
	if w != 0 {
		for i := range r.raw {
			r.raw[i] = w
		}
	}
	r.packed.Store(true)
	m.chargeMemory(out)
	return out
}
