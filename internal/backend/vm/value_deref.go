package vm

import "kigumi/internal/compiler/mir"

// deref follows cells, as every runtime entry point does.
func deref(v *obj) *obj {
	for v != nil && v.k >= kCell {
		if v.k == kFixed {
			v.expand(mir.Site{})
			break
		}
		v = v.inner
	}
	return v
}

// deref is deref carrying the active instruction's site into a packed array's
// expansion charge.
func (m *Machine) deref(v *obj) *obj {
	for v != nil && v.k >= kCell {
		if v.k == kFixed {
			v.expand(m.abortSite())
			break
		}
		v = v.inner
	}
	return v
}

// derefRaw is deref that leaves a compact array compact, for the operations that read it in place.
func derefRaw(v *obj) *obj {
	for v != nil && v.k == kCell {
		v = v.inner
	}
	return v
}
