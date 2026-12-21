package vm

func (m *Machine) pinWith(a []*obj, mutable bool) *obj {
	hd, ok := m.deref(a[0]).opaqueData().(int64)
	if !ok {
		m.abort("this pointer does not address a Pin; run the program with `kigumi build`")
	}
	v := m.cvalue(hd)
	if v == nil {
		m.abort("this pointer addresses a Pin that was already dropped")
	}
	c := v.opaqueData().(*sharedCtrl)
	if mutable {
		if c.borrow != 0 {
			m.abort("Pin is already borrowed")
		}
		c.borrow = -1
		defer func() { c.borrow = 0 }()
		return m.callValueLent(a[1], []*obj{c.cell})
	}
	if c.borrow < 0 {
		m.abort("Pin is exclusively borrowed")
	}
	c.borrow++
	defer func() { c.borrow-- }()
	return m.callValueLent(a[1], []*obj{c.cell.inner})
}
