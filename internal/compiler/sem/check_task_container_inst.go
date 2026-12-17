package sem

import (
	"maps"
	"slices"
)

func (r *Result) noteTaskContainerType(owner EntityID, t TypeID) {
	owner = r.bodyOwner(owner)
	if owner == 0 || !r.OpenType(t) {
		return
	}
	scan := escapeScan{need: func(arg TypeID, container string) {
		for _, p := range r.taskHoldingOf(arg).params {
			r.addTaskContainerNeed(owner, p, container)
		}
	}}
	r.escapeIn(t, map[TypeID]bool{}, &scan)
}

func (r *Result) addTaskContainerNeed(owner, p EntityID, container string) bool {
	if owner == 0 {
		return false
	}
	if r.taskContainerNeeds == nil {
		r.taskContainerNeeds = map[EntityID]map[EntityID]string{}
	}
	if r.taskContainerNeeds[owner] == nil {
		r.taskContainerNeeds[owner] = map[EntityID]string{}
	}
	if previous, ok := r.taskContainerNeeds[owner][p]; ok && previous <= container {
		return false
	}
	r.taskContainerNeeds[owner][p] = container
	return true
}

func (r *Result) checkTaskContainerInsts() {
	for changed := true; changed; {
		changed = false
		for _, fn := range slices.Sorted(maps.Keys(r.taskContainerNeeds)) {
			needs := r.taskContainerNeeds[fn]
			if r.Entities[fn].Kind != EntFn {
				continue
			}
			for _, use := range r.taskInsts[fn] {
				subst := instSubst(r.Fn(fn).TypeParams, use.inst)
				for _, p := range slices.Sorted(maps.Keys(needs)) {
					container := needs[p]
					t := subst[p]
					if t == 0 {
						continue
					}
					h := r.taskHoldingOf(t)
					key := taskEscapeKey{use.f, use.n}
					if h.hit && !r.taskEscapeSeen[key] {
						if r.taskEscapeSeen == nil {
							r.taskEscapeSeen = map[taskEscapeKey]bool{}
						}
						r.taskEscapeSeen[key] = true
						r.errAt(use.f, use.n, cTaskHandleStored, r.TypeString(t), container)
					}
					for _, outer := range h.params {
						changed = r.addTaskContainerNeed(use.caller, outer, container) || changed
					}
				}
			}
		}
	}
	for _, fn := range slices.Sorted(maps.Keys(r.taskContainerNeeds)) {
		needs := r.taskContainerNeeds[fn]
		if r.Entities[fn].Kind != EntFn {
			continue
		}
		for _, use := range r.taskInsts[fn] {
			subst := instSubst(r.Fn(fn).TypeParams, use.inst)
			for _, p := range slices.Sorted(maps.Keys(needs)) {
				container := needs[p]
				if t := subst[p]; t != 0 {
					h := r.taskHoldingOf(t)
					if !h.hit && len(h.ifaces) > 0 {
						r.deferHiddenTask(use.f, use.n, h.ifaces, cTaskHandleStored, r.TypeString(t), container)
					}
				}
			}
		}
	}
}
