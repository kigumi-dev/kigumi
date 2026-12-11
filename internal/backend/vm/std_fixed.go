package vm

// The hidden const argument N is the last one, as in native's rt_std_id.
func (m *Machine) fixedStd(key string, a0, a1 *obj) *obj {
	switch key {
	case "array.generate":
		return m.generateFixed(key, a0, a1.i)
	case "array.fromArray":
		if int64(len(a0.fields)) != a1.i {
			return m.none()
		}
		return m.someFixed(m.copyFixed(key, a0))
	case "array.fromArrayMove":
		if int64(len(a0.fields)) != a1.i {
			return m.none()
		}
		items := make([]*obj, len(a0.fields))
		for i, x := range a0.fields {
			items[i] = retain(x)
		}
		return m.someFixed(newFixed(key, a1.i, items))
	case "prelude.Bytes.toFixed":
		if int64(len(a0.str())) != a1.i {
			return m.none()
		}
		return m.someFixed(m.bytesFixed(key, a0.str()))
	case "array.toBytes":
		m.tick(1)
		out := make([]byte, len(a0.fields))
		for i, x := range a0.fields {
			out[i] = byte(deref(x).i)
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
	m        *Machine
	key      string
	out      *obj
	base     int
	done     bool
	reserved bool
}

// The whole store is taken up front, so an unsatisfiable n fails before anything is filled.
func (m *Machine) startReserved(key string, n int64) *fixedBuild {
	if m.birthRefused(key, 0) || n < 0 || uint64(n) > maxVMAlloc/8 {
		m.abort("out of memory")
	}
	if n > 0 && m.faultTick() {
		m.abort("out of memory")
	}
	m.reserveMemory(uint64(n) * 8)
	return &fixedBuild{m: m, key: key, out: newFixed(key, n, nil), base: len(m.frames), reserved: true}
}

func (m *Machine) startFixed(key string) *fixedBuild {
	if m.birthRefused(key, 0) {
		m.abort("out of memory")
	}
	return &fixedBuild{m: m, key: key, out: newFixed(key, 0, nil), base: len(m.frames)}
}

func (b *fixedBuild) release() {
	b.m.releaseProducedOnPanic(b.base, &b.done, func() []*obj { return []*obj{b.out} })
}

func (b *fixedBuild) add(item *obj) {
	if !b.reserved && !b.m.growFor(b.key, b.out, nil) {
		b.m.release(item)
		b.m.abort("out of memory")
	}
	b.out.fields = append(b.out.fields, item)
}

func (b *fixedBuild) finish() *obj {
	b.m.chargeMemory(b.out)
	b.done = true
	return b.out
}

func (m *Machine) generateFixed(key string, f *obj, n int64) *obj {
	b := m.startReserved(key, n)
	defer b.release()
	for i := range n {
		idx := mkInt(i, 64)
		m.scalarTick(idx)
		b.add(m.callValueLent(f, []*obj{idx}))
	}
	return m.pack(b.finish())
}

func (m *Machine) copyFixed(key string, src *obj) *obj {
	b := m.startFixed(key)
	defer b.release()
	for _, x := range src.fields {
		b.add(m.copiedResult(key, x))
	}
	return b.finish()
}

func (m *Machine) bytesFixed(key string, src []byte) *obj {
	b := m.startFixed(key)
	defer b.release()
	for _, x := range src {
		item := mkInt(int64(x), 8)
		m.scalarTick(item)
		b.add(item)
	}
	return b.finish()
}
