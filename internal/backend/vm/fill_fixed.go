package vm

func (m *Machine) fillFixed(key string, value *obj, n int64) *obj {
	if m.inlineResultCopy(key) {
		out := newFixed(key, 0, nil)
		for range n {
			out.fields = append(out.fields, m.copiedResult(key, value))
		}
		m.chargeMemory(out)
		return out
	}
	b := m.startReserved(key, n)
	defer b.release()
	for range n {
		b.add(m.copiedResult(key, value))
	}
	return m.pack(b.finish())
}
