package vm

import (
	"sync"
	"sync/atomic"
	"unsafe"

	"kigumi/internal/compiler/mir"
)

type fixedObj struct {
	obj
	raw    []int64
	elem   kind
	nk     int
	packed atomic.Bool
	view   atomic.Bool
	// owner is the machine whose memory budget must be charged when a packed
	// array expands into per-element objects; nil when no machine made it.
	owner *Machine
}

var packMin = 64

var expandMu sync.Mutex

func (v *obj) fixed() *fixedObj { return (*fixedObj)(unsafe.Pointer(v)) }

func (v *obj) isPacked() bool { return v.k == kFixed && v.fixed().packed.Load() }

func (v *obj) isItems() bool { return v.k == kArray || v.k == kFixed && !v.fixed().packed.Load() }

func fixedWith(items []*obj) *obj {
	v := newObj(kFixed)
	v.fields = make([]*obj, len(items))
	copy(v.fields, items)
	return v
}

func mkFixed(items []*obj) *obj { return fixedWith(items) }

func mkArrayLike(v *obj, items []*obj) *obj {
	if v.k == kFixed {
		return mkFixed(items)
	}
	return mkArray(items)
}

func (r *fixedObj) at(i int64) *obj {
	w := r.raw[i]
	switch r.elem {
	case kInt:
		return mkInt(w, r.nk)
	case kFloat:
		v := newObj(kFloat)
		v.i = w
		v.setNk(r.nk)
		return v
	case kChar:
		return mkChar(rune(w))
	}
	return mkBool(w != 0)
}

func (r *fixedObj) fits(v *obj) bool {
	if v == nil || v.k != r.elem {
		return false
	}
	return r.elem == kBool || r.elem == kChar || v.nkind() == r.nk
}

func (r *fixedObj) store(i int64, v *obj) bool {
	v = deref(v)
	if !r.fits(v) {
		return false
	}
	if r.elem == kBool {
		r.raw[i] = 0
		if v.b {
			r.raw[i] = 1
		}
		return true
	}
	r.raw[i] = v.i
	return true
}

// raw is kept so a reader that already saw the packed form can finish.
func (v *obj) expand(site mir.Site) {
	r := v.fixed()
	if !r.packed.Load() {
		return
	}
	expandMu.Lock()
	defer expandMu.Unlock()
	if !r.packed.Load() {
		return
	}
	items := make([]*obj, len(r.raw))
	for i := range items {
		items[i] = r.at(int64(i))
	}
	v.fields = items
	r.packed.Store(false)
	owner := r.owner
	r.owner = nil
	if owner != nil {
		owner.chargeMemoryDetached(v, site)
	}
}
