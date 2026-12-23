package sem

import "kigumi/internal/compiler/syntax"

// DemoteBoxedLend records a lend the built program could not keep direct, so the body that wrote it allocates after all.
func (r *Result) DemoteBoxedLend(file FileID, node syntax.NodeID) {
	site, ok := r.lendSites[lendSite{file, node}]
	if ok && !r.boxedLends[site] {
		r.pendingLends = append(r.pendingLends, site)
	}
}

// SettleLendDemotions re-infers the summaries without the demoted lends.
func (r *Result) SettleLendDemotions() {
	if len(r.pendingLends) == 0 {
		return
	}
	nodes := r.effectNodes()
	if r.boxedLends == nil {
		r.boxedLends = map[lendSite]bool{}
	}
	for _, s := range r.pendingLends {
		r.boxedLends[s] = true
	}
	r.pendingLends = nil
	r.inferSummaries(nodes)
	if r.noDefault || r.recoverableOnly {
		r.recheckProfiles(nodes)
	}
}

// profileDeferred: the built program answers for these allocations.
func (r *Result) profileDeferred(e EffectEdge) bool {
	return r.undemoted(e) || r.takenUnboxed(e) || witnessWhy(e.Why)
}

// demotableWhy: the built program demotes the sites where these allocations stay.
func demotableWhy(why uint8) bool { return why == whyLendCross || why == whyWitnessBind }

func (r *Result) undemoted(e EffectEdge) bool {
	return demotableWhy(e.Why) && !r.boxedLends[lendSite{e.File, e.Node}]
}

// ProfileTrusts reports whether the active allocation profile accepted fn, possibly on crossings it left to the built program.
func (r *Result) ProfileTrusts(fn EntityID) bool {
	switch {
	case r.recoverableOnly:
		return r.recoverable.safe[fn]
	case r.noDefault:
		return r.defaultOf(fn)
	}
	return false
}
