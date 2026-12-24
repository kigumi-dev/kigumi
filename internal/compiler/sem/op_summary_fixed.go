package sem

import "kigumi/internal/lang/isr"

// opFixedSummary is OpSummary's analogue of fixedSummary: a bodiless function with a reviewed contract
// takes the contract's facts; any other one is Untrusted, a std fn listed as allocation-free clearing only FactAlloc.
func (r *Result) opFixedSummary(id EntityID) (OpSummary, bool) {
	e := &r.Entities[id]
	if e.Kind == EntClosure {
		return OpSummary{}, false
	}
	if e.Kind != EntFn && e.Kind != EntContract && e.Kind != EntImplicitMain && e.Kind != EntTest {
		return OpSummary{Known: true}, true
	}
	info := r.Fn(id)
	if info.Body != 0 {
		return OpSummary{}, false
	}
	if offloadingCallbacks[r.stdKey(id)] {
		if s, ok := r.registryOpSummary(id); ok {
			if s.Facts[FactBlock].Maybe {
				s.Facts[FactBlock].Offloaded = true
			}
			if !r.workerThreads() {
				s.Facts[FactBlock] = OpFactState{}
			}
			return s, true
		}
	}
	if s, ok := trustedOpSummaries[r.stdKey(id)]; ok {
		return s, true
	}
	if s, ok := callbackOpSummaries[r.stdKey(id)]; ok {
		return s, true
	}
	if c, ok := r.isrContractOf(id); ok {
		return contractSummary(c), true
	}
	if s, ok := r.registryOpSummary(id); ok {
		return s, true
	}
	s := OpSummary{Known: true, Untrusted: true}
	s.Facts[FactAlloc] = OpFactState{Maybe: !info.AllocNone}
	for f := OpFact(0); f < numOpFacts; f++ {
		if f == FactAlloc || info.AllocNone {
			continue
		}
		s.Facts[f] = OpFactState{Maybe: true, Cause: OpCause{Unknown: true}}
	}
	if info.Blocking || directBlockingPrimitives[r.stdKey(id)] {
		s.Facts[FactBlock] = OpFactState{Maybe: true}
	}
	return s, true
}

func contractSummary(c isr.Contract) OpSummary {
	s := OpSummary{Known: true}
	switch c.Kind {
	case isr.Sync:
		s.Facts[FactSync] = OpFactState{Maybe: true, Contract: true}
		s.Contracts = c.ID
	case isr.MMIO:
		s.Facts[FactIO] = OpFactState{Maybe: true, Contract: true}
		s.Contracts = c.ID
	}
	return s
}

func unionContracts(a, b string) string {
	switch {
	case b == "" || a == b:
		return a
	case a == "":
		return b
	}
	set := map[string]bool{}
	for _, s := range []string{a, b} {
		for _, id := range splitContracts(s) {
			set[id] = true
		}
	}
	return joinContracts(set)
}

// registryOpSummary is a bodiless std fn's summary from its stdops.reg row: allocation from the `alloc` line,
// every other fact from the `facts` line. A requirement of an interface has no facts of its own; call sites merge its implementations.
func (r *Result) registryOpSummary(id EntityID) (OpSummary, bool) {
	if r.isIfaceRequirement(id) {
		return OpSummary{Known: true, Untrusted: true}, true
	}
	if !r.Packages[r.Entities[id].Pkg].Std {
		return OpSummary{}, false
	}
	words, ok := bodilessOpFacts[r.stdKey(id)]
	if !ok {
		return OpSummary{}, false
	}
	s := OpSummary{Known: true, Untrusted: true}
	s.Facts[FactAlloc] = OpFactState{Maybe: !r.bodilessAllocFree(id)}
	for _, f := range words {
		s.Facts[f] = OpFactState{Maybe: true}
	}
	return s, true
}
