package vm

// The hidden const argument N is the last one, as in native's rt_std_id.
func (m *Machine) fixedStd(key string, a0, a1 *obj) *obj {
	switch key {
	case "array.generate":
		return m.generateFixed(a0, a1.i)
	case "array.fromArray":
		if int64(len(a0.fields)) != a1.i {
			return m.none()
		}
		return m.someFixed(m.copyFixed(key, a0))
	case "array.fromArrayMove":
		if int64(len(a0.fields)) != a1.i {
			return m.none()
		}
		return m.someFixed(m.moveFixed(a0))
	case "prelude.Bytes.toFixed":
		if int64(len(a0.str())) != a1.i {
			return m.none()
		}
		return m.someFixed(m.bytesFixed(a0.str()))
	case "array.toBytes":
		m.tick(1)
		out := make([]byte, len(a0.fields))
		for i, x := range a0.fields {
			out[i] = byte(m.deref(x).i)
		}
		return mkBytes(out)
	}
	return nil
}

func (m *Machine) someFixed(out *obj) *obj {
	if m.wrapRefused(1) {
		m.release(out)
		m.abort("out of memory")
	}
	return m.some(m.pack(out))
}

type fixedBuild struct {
	m    *Machine
	out  *obj
	base int
	done bool
}

// Native takes the header and all n slots as one allocation, so an unsatisfiable n fails before anything is filled.
func (m *Machine) startFixed(n int64) *fixedBuild {
	if n < 0 || uint64(n) > maxVMAlloc/8 || m.faultTick() {
		m.abort("out of memory")
	}
	m.reserveMemory(uint64(n) * 8)
	return &fixedBuild{m: m, out: mkFixed(nil), base: len(m.frames)}
}

func (b *fixedBuild) release() {
	b.m.releaseProducedOnPanic(b.base, &b.done, func() []*obj { return []*obj{b.out} })
}

func (b *fixedBuild) add(item *obj) {
	b.out.fields = append(b.out.fields, item)
}

func (b *fixedBuild) finish() *obj {
	b.m.chargeMemory(b.out)
	b.done = true
	return b.out
}

func (m *Machine) generateFixed(f *obj, n int64) *obj {
	b := m.startFixed(n)
	defer b.release()
	for i := range n {
		idx := mkInt(i, 64)
		m.scalarTick(idx)
		b.add(m.generateItem(f, idx))
	}
	return m.pack(b.finish())
}

func (m *Machine) generateItem(f, idx *obj) (item *obj) {
	defer m.release(idx)
	return m.callValueLent(f, []*obj{idx})
}

func (m *Machine) copyFixed(key string, src *obj) *obj {
	b := m.startFixed(int64(len(src.fields)))
	defer b.release()
	for _, x := range src.fields {
		b.add(m.copiedResult(key, x))
	}
	return b.finish()
}

func (m *Machine) moveFixed(src *obj) *obj {
	b := m.startFixed(int64(len(src.fields)))
	defer b.release()
	for _, x := range src.fields {
		b.add(retain(x))
	}
	return b.finish()
}

func (m *Machine) bytesFixed(src []byte) *obj {
	b := m.startFixed(int64(len(src)))
	defer b.release()
	for _, x := range src {
		item := mkInt(int64(x), 8)
		m.scalarTick(item)
		b.add(item)
	}
	return b.finish()
}
