package sem

// RootForwardFrames reruns the root-bridge reach and counts its calleeHopsWith frames.
func RootForwardFrames(r *Result) int {
	runner := r.rootRunner()
	if runner == 0 {
		return 0
	}
	return r.inferRootRun(r.effectNodes(), runner).forwardFrames
}

// SetBodyOrder makes the check visit bodies in the order reorder returns.
func (m *Module) SetBodyOrder(reorder func(*Result, []EntityID) []EntityID) { m.bodyOrder = reorder }

// IsStdEntity reports whether id is declared in a std package.
func (r *Result) IsStdEntity(id EntityID) bool { return r.Packages[r.Entities[id].Pkg].Std }

// VarKeyedMemos counts the memo entries whose key type holds an inference variable.
func (r *Result) VarKeyedMemos() map[string]int {
	out := map[string]int{}
	for k := range r.conformMemo {
		if r.Types.ContainsVar(k.t) {
			out["conformMemo"]++
		}
	}
	for t := range r.dropMemo {
		if r.Types.ContainsVar(t) {
			out["dropMemo"]++
		}
	}
	for t := range r.opDropMemo {
		if r.Types.ContainsVar(t) {
			out["opDropMemo"]++
		}
	}
	for t := range r.ctorMemo {
		if r.Types.ContainsVar(t) {
			out["ctorMemo"]++
		}
	}
	for t := range r.taskHolds {
		if r.Types.ContainsVar(t) {
			out["taskHolds"]++
		}
	}
	for t := range r.driverHolds {
		if r.Types.ContainsVar(t) {
			out["driverHolds"]++
		}
	}
	return out
}
