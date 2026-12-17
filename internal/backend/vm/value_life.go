package vm

import "sync/atomic"

// Mirrors the native rt_cellset.
func (m *Machine) cellSet(c *obj, v *obj) {
	if c == nil || c.k != kCell {
		m.abort("a `mut self` receiver reached the runtime without its cell")
	}
	old := c.inner
	c.inner = v
	m.release(old)
}

// release drops one reference; the machine runs the drop hook and frees
// the children when it was the last.
func (m *Machine) release(v *obj) { m.releaseAt(v, 0) }

func (m *Machine) releaseAt(v *obj, d int) {
	if v == nil {
		return
	}
	if rc := atomic.LoadInt32(&v.rc); rc <= 0 {
		m.trace.rcOp("release", v)
		if rc == 0 && v.k == kFree {
			noteFreedRelease()
		}
		return
	}
	if atomic.AddInt32(&v.rc, -1) == 0 {
		m.trace.rcOp("release", v)
		m.freeAt(v, d)
		return
	}
	m.trace.rcOp("release", v)
}

// hostWins: the host entry runs instead of the lowered body, unless NoAccel is set and it is no stand-in.
func (m *Machine) hostWins(key string, lowered bool) bool {
	return !lowered || !m.opts.NoAccel || standIns[key]
}

func (m *Machine) free(v *obj) { m.freeAt(v, 0) }

func (m *Machine) releasePartial(v *obj) {
	if v == nil {
		return
	}
	if rc := atomic.LoadInt32(&v.rc); rc <= 0 {
		return
	}
	if atomic.AddInt32(&v.rc, -1) == 0 {
		m.freePartial(v)
	}
}

func (m *Machine) freePartial(v *obj) { m.freeDeep(v, true) }

func (m *Machine) freeAt(v *obj, d int) {
	if m.opts.SecretSan {
		m.clearLabel(v)
	}
	switch v.k {
	case kInt, kFloat, kChar:
		tracked := v.live
		*v = obj{k: kFree, i: freedWord}
		if liveTrack.Load() {
			liveDropped(tracked)
			return
		}
		if len(m.pool) < scalarPoolMax {
			m.pool = append(m.pool, v)
		}
		return
	}
	if d >= freeDepthMax {
		m.freeDeep(v, false)
		return
	}
	m.unchargeMemory(v)
	var fault *Panic
	d++
	switch v.k {
	case kRecord:
		setImmortal(v)
		fault = m.runDropHook(v, nil)
		atomic.StoreInt32(&v.rc, 0)
		for i := len(v.fields) - 1; i >= 0; i-- {
			if !m.borrowField(v, i) {
				fault = m.releaseChildAt(v.fields[i], fault, d)
			}
		}
	case kVariant:
		for _, p := range v.fields {
			fault = m.releaseChildAt(p, fault, d)
		}
	case kArray, kFixed:
		for i := len(v.fields) - 1; i >= 0; i-- {
			fault = m.releaseChildAt(v.fields[i], fault, d)
		}
		if v.k == kFixed {
			v.fixed().raw = nil
		}
	case kBox, kCell:
		if v.k != kCell || !v.b {
			fault = m.releaseChildAt(v.inner, fault, d)
		}
	case kClosure:
		fault = m.releaseChildAt(v.cenv(), fault, d)
	case kOpaque:
		if queue, ok := m.closeReceiver(v); ok {
			for _, c := range queue {
				fault = m.releaseChildAt(c, fault, d)
			}
		} else {
			m.freeOpaqueAt(v, d)
		}
	}
	dropExtension(v)
	// A freed object is poisoned so a later use is caught, like -DKIGUMI_RC_CHECK.
	tracked := v.live
	*v = obj{k: kFree}
	if liveTrack.Load() {
		liveDropped(tracked)
	}
	m.raiseJoined(fault)
}

// copy duplicates a value the way rt_copy does: structural values deeply,
// resources and everything else by reference. Each level charges its own
// approxSize before returning, not only the outermost caller, since
// approxSize is shallow (a spine, not a subtree) (alloc_budget.go).
func (m *Machine) copy(v *obj) *obj {
	if v == nil {
		return v
	}
	switch v.k {
	case kRecord:
		if m.isResource(v.ent) {
			return retain(v)
		}
		c := mkRecord(v.ent, v.fields)
		for i := range c.fields {
			if !m.borrowField(v, i) {
				c.fields[i] = m.copy(c.fields[i])
			}
		}
		m.chargeMemory(c)
		return m.inheritLabel(v, c)
	case kVariant:
		c := mkVariant(v.ent, v.fields)
		for i := range c.fields {
			c.fields[i] = m.copy(c.fields[i])
		}
		m.chargeMemory(c)
		return m.inheritLabel(v, c)
	case kFixed:
		if v.isPacked() {
			return m.copyPacked(v)
		}
		fallthrough
	case kArray:
		c := mkArrayLike(v, v.fields)
		for i := range c.fields {
			c.fields[i] = m.copy(c.fields[i])
		}
		if v.isRawView() {
			c.fixed().view.Store(true)
		}
		m.chargeMemory(c)
		return m.inheritLabel(v, c)
	case kBox:
		c := newObj(kBox)
		c.i, c.inner = v.i, m.copy(v.inner)
		m.chargeMemory(c)
		return m.inheritLabel(v, c)
	}
	return retain(v)
}

// writableInside mirrors the native rt_copy_mut's test.
func (m *Machine) writableInside(v *obj) bool {
	if v == nil {
		return false
	}
	switch v.k {
	case kArray, kFixed, kBox:
		return true
	case kRecord:
		if m.r.RecordWritable(v.ent) {
			return true
		}
		if m.isResource(v.ent) {
			return false
		}
		for i, f := range v.fields {
			if !m.borrowField(v, i) && m.writableInside(f) {
				return true
			}
		}
	case kVariant:
		for _, f := range v.fields {
			if m.writableInside(f) {
				return true
			}
		}
	}
	return false
}
