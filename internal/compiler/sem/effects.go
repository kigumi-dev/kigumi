package sem

import (
	"cmp"
	"slices"
)

// Effect summaries: a bodiless or declared-`pure` node is fixed (a pure body still infers allocation);
// every other body starts pure and allocation-free and loses what its edges deny.

func (r *Result) checkEffects() {
	nodes := r.effectNodes()
	r.settleBoxedParams()
	r.dropSharedValueAllocs(nodes)
	r.dropDirectBuildAllocs(nodes)
	r.settleEnvCaptures(nodes)
	r.inferSummaries(nodes)
	for _, id := range nodes {
		r.checkContracts(id)
	}
	r.inferDefault(nodes)
	r.inferOpSummaries(nodes)
	if r.noDefault {
		r.checkDefaultAllocator()
	}
	if r.recoverableOnly {
		r.checkRecoverableOnly(nodes)
	}
}

func (r *Result) effectNodes() []EntityID {
	var out []EntityID
	for id := 1; id < len(r.Entities); id++ {
		e := &r.Entities[id]
		if e.Flags&EfPoison != 0 {
			continue
		}
		switch e.Kind {
		case EntFn:
			if r.Fn(EntityID(id)).Body != 0 && r.Entities[e.Parent].Kind != EntInterface {
				out = append(out, EntityID(id))
			}
		case EntContract, EntImplicitMain, EntTest, EntClosure:
			out = append(out, EntityID(id))
		}
	}
	slices.SortStableFunc(out, r.compareBySource)
	return out
}

// compareBySource orders entities by non-std, then position, so closures minted during body checks sort the same in any body order.
func (r *Result) compareBySource(a, b EntityID) int {
	ea, eb := &r.Entities[a], &r.Entities[b]
	switch {
	case ea.File == 0 || eb.File == 0:
		if ea.File != eb.File {
			return cmp.Compare(ea.File, eb.File) * -1
		}
		return cmp.Compare(a, b)
	case ea.File != eb.File || ea.Node != eb.Node:
		if r.siteBefore(ea.File, ea.Node, eb.File, eb.Node) {
			return -1
		}
		return 1
	}
	return cmp.Compare(a, b)
}

// dropSharedValueAllocs drops the construction edges nothing allocates for.
func (r *Result) dropSharedValueAllocs(nodes []EntityID) {
	for _, id := range nodes {
		edges := r.edgesPtr(id)
		*edges = slices.DeleteFunc(*edges, func(e EffectEdge) bool {
			return e.Kind == EdgeAlloc && e.Why == whySharedValue
		})
	}
}

func (r *Result) dropDirectBuildAllocs(nodes []EntityID) {
	for _, id := range nodes {
		edges := r.edgesPtr(id)
		*edges = slices.DeleteFunc(*edges, func(e EffectEdge) bool {
			switch {
			case e.Captured && !r.directClosureEnt(id):
				return true
			case e.Why == whyInlined:
				return true
			case e.Why == whyBoxedArg:
				return !r.boxedParams[e.Param]
			case e.Kind != EdgeAlloc:
				return false
			case directCrossWhy(e.Why):
				return !r.DirectAgg(e.Type)
			case boxWhy(e.Why):
				return !r.boxCharged(e.Why, e.Type)
			}
			return e.Why == whyBuild && r.DirectAgg(e.Type)
		})
	}
}

func (r *Result) edgesPtr(id EntityID) *[]EffectEdge {
	if r.Entities[id].Kind == EntClosure {
		return &r.closure(id).Edges
	}
	return &r.Fn(id).Edges
}

func (r *Result) edgesOf(id EntityID) []EffectEdge {
	if r.Entities[id].Kind == EntClosure {
		return r.closure(id).Edges
	}
	return r.Fn(id).Edges
}

func (r *Result) summaryPtr(id EntityID) *EffectSummary {
	if r.Entities[id].Kind == EntClosure {
		return &r.closure(id).Summary
	}
	return &r.Fn(id).Summary
}

func (r *Result) fixedSummary(id EntityID) (EffectSummary, bool) {
	e := &r.Entities[id]
	if e.Kind == EntClosure {
		return EffectSummary{}, false
	}
	if e.Kind != EntFn && e.Kind != EntContract && e.Kind != EntImplicitMain && e.Kind != EntTest {
		return EffectSummary{}, true
	}
	info := r.Fn(id)
	if r.derivedInferred(id) {
		return EffectSummary{}, false
	}
	if info.Body == 0 || info.Declared&EffPure != 0 {
		s := EffectSummary{Pure: info.Declared&EffPure != 0, Known: true}
		if info.Body == 0 {
			s.Noalloc = info.AllocNone || r.bodilessAllocFree(id) || r.protoAllocFree(id)
		} else {
			s.Noalloc = info.Summary.Noalloc || r.protoAllocFree(id)
		}
		if s.Pure {
			s.MutSelf, s.MutParams = r.signatureMutations(id)
			s.MutOnly = s.MutSelf || s.MutParams != 0
		}
		return s, true
	}
	return EffectSummary{}, false
}

// pureBodied is a body whose purity is declared but whose allocation is still inferred.
func (r *Result) pureBodied(id EntityID) bool {
	if r.Entities[id].Kind == EntClosure {
		return false
	}
	info := r.Fn(id)
	return info.Body != 0 && info.Declared&EffPure != 0 && !r.derivedInferred(id)
}

func (r *Result) summary(id EntityID) EffectSummary {
	if s, ok := r.fixedSummary(id); ok {
		return s
	}
	return *r.summaryPtr(id)
}

func (r *Result) inferSummaries(nodes []EntityID) {
	var inferred []EntityID
	for _, id := range nodes {
		if _, fixed := r.fixedSummary(id); !fixed {
			inferred = append(inferred, id)
			*r.summaryPtr(id) = EffectSummary{Pure: true, Noalloc: true, Known: true}
		} else if r.pureBodied(id) {
			inferred = append(inferred, id)
			r.summaryPtr(id).Noalloc = true
		}
	}
	for changed := true; changed; {
		changed = false
		for _, id := range inferred {
			s := r.summaryPtr(id)
			if r.pureBodied(id) {
				kept := true
				for _, e := range r.edgesOf(id) {
					kept = kept && r.edgeAllows(e, modAllocFree)
				}
				if kept != s.Noalloc {
					s.Noalloc, changed = kept, true
				}
				continue
			}
			pure, free := true, true
			mutSelf, mutParams := r.signatureMutations(id)
			mutOther := false
			var ownMut uint64
			for _, e := range r.edgesOf(id) {
				r.deferredClaims = r.deferredClaims || e.Kind == EdgeAlloc && demotableWhy(e.Why)
				free = free && r.edgeAllows(e, modAllocFree)
				switch e.Kind {
				case EdgeMutateCaller:
					if self, bit, ok := r.ownMutation(id, e.Target); ok {
						mutSelf = mutSelf || self
						if !self {
							mutParams |= bit
						}
					} else if bit, ok := r.closureOwnParam(id, e.Target); ok {
						ownMut |= bit
					} else {
						mutOther = true
					}
				case EdgeCall, EdgeWitness:
					ts := r.summary(e.Target)
					if ts.MutOnly {
						ms, mp, own, other := r.callMutations(e, ts)
						mutSelf = mutSelf || ms
						mutParams |= mp
						ownMut |= own
						mutOther = mutOther || other || own != 0 && r.Entities[id].Kind != EntClosure
						continue
					}
					if ts.Pure {
						continue
					}
					mutOther = true
					continue
				default:
					if !r.edgeAllows(e, EffPure) {
						mutOther = true
					}
				}
			}
			ownMutOnly := ownMut != 0 && !mutSelf && mutParams == 0 && !mutOther
			pure = pure && ownMut == 0 && !mutSelf && mutParams == 0 && !mutOther
			pure = pure || r.derivedInferred(id)
			mutOnly := !pure && !mutOther && (mutSelf || mutParams != 0)
			if r.Entities[id].Kind == EntClosure {
				ci := r.closure(id)
				if ci.OwnMut != ownMut || ci.OwnMutOnly != ownMutOnly {
					ci.OwnMut, ci.OwnMutOnly = ownMut, ownMutOnly
					changed = true
				}
			}
			if pure != s.Pure || free != s.Noalloc || mutSelf != s.MutSelf || mutParams != s.MutParams || mutOnly != s.MutOnly {
				s.Pure, s.Noalloc = pure, free
				s.MutSelf, s.MutParams, s.MutOnly = mutSelf, mutParams, mutOnly
				changed = true
			}
		}
	}
}

// Origins of a call argument or receiver in the caller's frame.
const (
	argRootLocal   int16 = -1
	argRootUnknown int16 = -2
	argRootSelf    int16 = -3
	// Roots at or below argRootOwnBase name the enclosing closure's own parameters, counted down from it.
	argRootOwnBase int16 = -16
)

// ownMutation names where a write inside id lands: the receiver, an explicit
// parameter, or neither (a captured value, which is never pure).
func (r *Result) ownMutation(id, target EntityID) (self bool, bit uint64, ok bool) {
	if target == 0 || r.Entities[id].Kind != EntFn {
		return false, 0, false
	}
	info := r.Fn(id)
	if target == info.SelfParam {
		return true, 0, true
	}
	if i := slices.Index(info.Params, target); i >= 0 && i < 64 {
		return false, 1 << uint(i), true
	}
	return false, 0, false
}

// closureOwnParam names which of a closure's own parameters a write lands in.
func (r *Result) closureOwnParam(id, target EntityID) (bit uint64, ok bool) {
	if target == 0 || r.Entities[id].Kind != EntClosure {
		return 0, false
	}
	if i := slices.Index(r.closure(id).Params, target); i >= 0 && i < 64 {
		return 1 << uint(i), true
	}
	return 0, false
}

// signatureMutations reads a std API's declared mutability: `mut self` writes
// the caller's receiver cell, a `&mut` parameter may write what the caller
// passed. Std bodies are trusted contracts, so their bodies are not rechecked.
func (r *Result) signatureMutations(id EntityID) (self bool, params uint64) {
	if r.Entities[id].Kind != EntFn || !r.Packages[r.Entities[id].Pkg].Std {
		return false, 0
	}
	info := r.Fn(id)
	if info.SelfParam != 0 && r.Entities[info.SelfParam].Flags&EfMut != 0 {
		self = true
	}
	for i, p := range info.Params {
		if i >= 64 {
			break
		}
		t := r.Entities[p].Type
		if r.Types.Kind(t) == KRef && r.Types.RefMut(t) {
			params |= 1 << uint(i)
		}
	}
	return self, params
}

// callMutations maps a mut-only callee's mutation positions onto the caller:
// the receiver and arguments rooted in caller storage become this body's
// mutation, a fresh local stays internal, and an unknown origin is unsafe.
func (r *Result) callMutations(e EffectEdge, ts EffectSummary) (self bool, params, own uint64, other bool) {
	add := func(root int16) {
		switch {
		case root == argRootLocal:
		case root == argRootSelf:
			self = true
		case root == argRootUnknown:
			other = true
		case root <= argRootOwnBase && argRootOwnBase-root < 64:
			own |= 1 << uint(argRootOwnBase-root)
		default:
			if root >= 0 && root < 64 {
				params |= 1 << uint(root)
			} else {
				other = true
			}
		}
	}
	if ts.MutSelf {
		if !e.RecvKnown {
			other = true
		} else {
			add(e.RecvRoot)
		}
	}
	for i := 0; i < 64; i++ {
		if ts.MutParams&(1<<uint(i)) == 0 {
			continue
		}
		if i >= int(e.ArgCount) {
			other = true
			continue
		}
		add(e.ArgRoots[i])
	}
	return self, params, own, other
}

// modAllocFree is the summary query edgeAllows answers for allocation; no declaration or type carries it.
const modAllocFree Effects = 1 << 7

func (r *Result) edgeAllows(e EffectEdge, mod Effects) bool {
	switch e.Kind {
	case EdgeCall, EdgeWitness:
		s := r.summary(e.Target)
		if mod != EffPure {
			return s.Noalloc
		}
		if s.MutOnly {
			self, params, own, other := r.callMutations(e, s)
			return !other && !self && params == 0 && own == 0
		}
		return s.Pure
	case EdgeCallback:
		if e.Param != 0 && !slices.Contains(r.Fn(r.Entities[e.Param].Parent).CalledParams, e.Param) {
			return true
		}
		if e.Target != 0 {
			return allows(r.summary(e.Target), mod) || mod == EffPure && r.writesOnlyLocalLends(e)
		}
		return e.Mods&mod != 0
	case EdgeParamCall, EdgeWitnessCall:
		return true
	case EdgeIO:
		return false
	case EdgeMutateCaller, EdgeUnsafe:
		return mod != EffPure
	case EdgeAlloc:
		return mod != modAllocFree || r.undemoted(e)
	case EdgeDrop:
		return allows(r.dropEffect(e.Type), mod)
	}
	return true
}

func allows(s EffectSummary, mod Effects) bool {
	if mod == EffPure {
		return s.Pure
	}
	return s.Noalloc
}

func modName(Effects) string { return "pure" }
