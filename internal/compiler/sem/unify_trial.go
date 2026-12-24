package sem

func (v *varStore) mark() int { return len(v.trail) }

// pendingLiteral reports whether t is a variable that will settle to a
// numeric default.
func (v *varStore) pendingLiteral(t TypeID) bool {
	i, ok := v.index(v.resolve(t))
	return ok && v.pending[i] != 0
}

func (v *varStore) count() int { return len(v.binding) }

func (v *varStore) rollback(mark int) {
	for len(v.trail) > mark {
		entry := v.trail[len(v.trail)-1]
		v.trail = v.trail[:len(v.trail)-1]
		if entry.hasTo {
			j := entry.to
			v.pending[j] = entry.oldPending
			if entry.oldLits <= len(v.lits[j]) {
				v.lits[j] = v.lits[j][:entry.oldLits]
			}
			v.keepOpen[j] = entry.oldKeep
			v.letOpen[j] = entry.oldLet
			v.intLocal[j] = entry.oldLocal
			v.intDepth[j] = entry.oldDepth
		}
		v.setBinding(entry.from, 0)
	}
}

// poisonFrom retires the trial variables created since start.
func (v *varStore) poisonFrom(start int) {
	for i := start; i < len(v.binding); i++ {
		if v.binding[i] == 0 {
			v.setBinding(uint32(i), TyPoison)
		}
	}
}
