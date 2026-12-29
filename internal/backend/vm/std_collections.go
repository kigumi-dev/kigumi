package vm

// collection implements the array primitives; nil for other keys.
func (m *Machine) collection(key string, a []*obj, a0, a1, a2 *obj) *obj {
	switch key {
	case "array.Array.empty":
		if m.birthRefused(key, 0) {
			m.abort("out of memory")
		}
		return newArray(key, 0, nil)
	case "array.Array.of":
		return retain(a0)
	case "array.Array.push":
		if !m.growFor(key, a0, nil) {
			m.abort("out of memory")
		}
		a0.fields = append(a0.fields, retain(a[1]))
		// Growth happens in place on a0, not on the Void this returns, so
		// the sandbox's per-call chargeMemory(result) never sees it.
		m.chargeMemory(a0)
		return unitObj
	case "array.Array.growBy":
		return mkBool(uint64(a1.i) < maxVMAlloc && m.growFor(key, a0, a1))
	case "prelude.Bytes.pushTo":
		if !m.growFor(key, a1, a0) {
			return mkBool(false)
		}
		for _, b := range a0.str() {
			a1.fields = append(a1.fields, mkInt(int64(b), 8))
		}
		m.chargeMemory(a1)
		return mkBool(true)
	case "array.Array.pushCopy":
		if !m.growFor(key, a0, nil) {
			return mkBool(false)
		}
		if !m.writableInside(a1) {
			a0.fields = append(a0.fields, retain(a1))
		} else if x, ok := m.copyTry(a1); ok {
			a0.fields = append(a0.fields, x)
		} else {
			return mkBool(false)
		}
		m.chargeMemory(a0)
		return mkBool(true)
	case "array.Array.len":
		return mkInt(int64(len(a0.fields)), 64)
	case "array.Array.count":
		return mkInt(int64(len(a0.fields)), 0)
	case "array.Array.get":
		if a1.i < 0 || a1.i >= int64(len(a0.fields)) {
			return m.none()
		}
		return m.copiedResult(key, a0.fields[a1.i])
	case "array.Array.first":
		if len(a0.fields) == 0 {
			return m.none()
		}
		return m.copiedResult(key, a0.fields[0])
	case "array.Array.last":
		if len(a0.fields) == 0 {
			return m.none()
		}
		return m.copiedResult(key, a0.fields[len(a0.fields)-1])
	case "array.Array.with":
		if a1.i < 0 || a1.i >= int64(len(a0.fields)) {
			return m.none()
		}
		return m.some(m.callValueLent(a2, []*obj{a0.fields[a1.i]}))
	case "array.Array.withMut", "prelude.FixedArray.withMut":
		if a1.i < 0 || a1.i >= int64(len(a0.fields)) {
			return m.none()
		}
		// A scalar element aliases its obj on copy, so the callback
		// writes through a cell instead; the slot takes it back after.
		cell := mkCell(a0.fields[a1.i])
		defer func() {
			m.joinWrite(a0, cell.inner)
			a0.fields[a1.i], cell.inner = cell.inner, nil
			m.release(cell)
		}()
		return m.some(m.callValueLent(a2, []*obj{cell}))
	case "array.Array.takeAt":
		i := a1.i
		if i < 0 || i >= int64(len(a0.fields)) {
			return m.none()
		}
		x := a0.fields[i]
		if n := int64(len(a0.fields)); i < n-1-i {
			copy(a0.fields[1:i+1], a0.fields[:i])
			a0.fields[0] = nil
			a0.fields = a0.fields[1:]
		} else {
			a0.fields = append(a0.fields[:i], a0.fields[i+1:]...)
		}
		m.chargeMemory(a0)
		return m.some(x)
	}
	return nil
}
