package sem

import "kigumi/internal/compiler/syntax"

// checkContracts reports every edge of a declared `pure`/`noalloc` node that breaks the contract,
// and every closure or fn item coerced to a contracted fn type whose summary falls short.
func (r *Result) checkContracts(id EntityID) {
	var declared Effects
	if r.Entities[id].Kind != EntClosure {
		declared = r.Fn(id).Declared & (EffPure | EffNoalloc)
	}
	for _, e := range r.edgesOf(id) {
		if e.Kind == EdgeContract {
			r.checkContractEdge(e, EffPure|EffNoalloc)
			continue
		}
		// The built program's alloc-claim check answers for a crossing an instantiation takes unboxed or a callee takes by value.
		if e.Kind == EdgeAlloc && (r.takenUnboxed(e) || witnessWhy(e.Why) || demotableWhy(e.Why)) {
			r.deferredClaims = r.deferredClaims || declared&EffNoalloc != 0
			continue
		}
		for _, mod := range []Effects{EffPure, EffNoalloc} {
			if declared&mod == 0 {
				continue
			}
			// A std API's `pure` contract excludes I/O and other external
			// effects, but its `mut self`/`&mut` signature says it may alter
			// the storage those callers pass; call sites judge the origin.
			if mod == EffPure && (r.pureIsMutationContract(id, e) || r.pureTrustsUnsafe(id, e)) {
				continue
			}
			if !r.edgeAllows(e, mod) {
				r.reportEdge(e, mod)
			}
		}
	}
}

func (r *Result) checkContractEdge(e EffectEdge, only Effects) {
	target := e.Target
	s := r.summary(target)
	fn := r.Entities[target].Kind == EntFn
	for _, mod := range []Effects{EffPure, EffNoalloc} {
		if e.Mods&mod == 0 || only&mod == 0 {
			continue
		}
		d := r.fnDeferral(target, mod)
		if !fn && allows(s, mod) && r.closureCalledParam(target, mod) == 0 {
			continue
		}
		if fn && allows(s, mod) && !d.any() {
			continue
		}
		if fn && allows(s, mod) && len(d.params) > 0 && !d.other {
			r.reportDeferredParam(e, target, d.params[0], mod)
			continue
		}
		why := r.violationText(target, mod)
		if r.Entities[target].Kind == EntClosure {
			r.closureContractErr(e, modName(mod), why)
		} else {
			r.errAt(e.File, e.Node, cFnItemContract, r.Entities[target].Name, modName(mod), why)
		}
	}
}

// reportDeferredParam covers an erasure whose only obstacle is a forwarded fn-typed
// parameter: it names the parameter and says how to fix it.
func (r *Result) reportDeferredParam(e EffectEdge, target, param EntityID, mod Effects) {
	name, m, pname := r.Entities[target].Name, modName(mod), r.Entities[param].Name
	help := "declare `" + pname + "` as `" + m + " fn(...)`, or call `" + name + "` directly instead of using it as a value"
	r.errAt(e.File, e.Node, cFnItemContractParam, name, m, pname, help)
}

func (r *Result) violationText(target EntityID, mod Effects) string {
	if why, ok := r.closureParamViolation(target, mod); ok {
		return why
	}
	for _, e := range r.edgesOf(target) {
		if e.Kind == EdgeContract || r.edgeAllows(e, mod) {
			continue
		}
		switch e.Kind {
		case EdgeCall, EdgeWitness:
			if lit, ok := r.arrayLiteralAt(e.File, e.Node); ok {
				return "builds `" + lit + "`"
			}
			return "calls `" + r.Entities[e.Target].Name + "`"
		case EdgeCallback:
			return "calls `" + r.exprName(e.File, e.Node) + "`"
		case EdgeIO:
			return "performs I/O"
		case EdgeMutateCaller:
			return "mutates `" + r.exprName(e.File, e.Node) + "`"
		case EdgeUnsafe:
			return "contains `unsafe`"
		case EdgeAlloc:
			return "allocates"
		case EdgeDrop:
			return "drops `" + r.TypeString(e.Type) + "`"
		}
	}
	if r.Entities[target].Kind == EntFn {
		info := r.Fn(target)
		if len(info.CalledFieldParams) > 0 {
			key := info.CalledFieldParams[0]
			return "calls `" + r.Entities[key.Param].Name + "." + r.Entities[key.Field].Name + "`"
		}
		if len(info.CalledWitnessReqs) > 0 {
			key := info.CalledWitnessReqs[0]
			return "calls `" + r.Entities[key.Param].Name + "." + r.Entities[key.Req].Name + "`"
		}
		if d := r.fnDeferral(target, mod); len(d.params) > 0 {
			return "calls `" + r.Entities[d.params[0]].Name + "`"
		}
	}
	if _, fixed := r.fixedSummary(target); fixed {
		return "not declared `" + modName(mod) + "`"
	}
	return "inferred"
}

func (r *Result) reportContractEdge(e EffectEdge, mod Effects) {
	pure := mod == EffPure
	switch e.Kind {
	case EdgeCall, EdgeWitness, EdgeKnownCall:
		name := r.Entities[e.Target].Name
		if _, lit := r.arrayLiteralAt(e.File, e.Node); lit || r.Entities[e.Target].Kind == EntClosure {
			name = r.exprName(e.File, e.Node)
		}
		switch {
		case pure && r.summary(e.Target).MutOnly:
			r.errAt(e.File, e.Node, cImpureMutation, r.exprName(e.File, e.Node))
		case pure && r.Entities[r.Entities[e.Target].Parent].Kind == EntInterface:
			r.errAt(e.File, e.Node, cImpureWitness, name, r.entityName(r.Entities[e.Target].Parent))
		case pure:
			r.errAt(e.File, e.Node, cImpureCall, name)
		default:
			r.errAt(e.File, e.Node, cAllocCall, name)
		}
	case EdgeCallback:
		switch {
		case e.Target != 0 && r.Entities[e.Target].Kind == EntClosure:
			r.closureContractErr(e, modName(mod), r.violationText(e.Target, mod))
		case e.Target != 0:
			r.errAt(e.File, e.Node, cFnItemContract, r.Entities[e.Target].Name, modName(mod), r.violationText(e.Target, mod))
		case pure:
			r.errAt(e.File, e.Node, cImpureCallback, r.exprName(e.File, e.Node))
		default:
			r.errAt(e.File, e.Node, cAllocCallback, r.exprName(e.File, e.Node))
		}
	case EdgeIO:
		if pure {
			r.errAt(e.File, e.Node, cImpureIO, r.Entities[e.Target].Name)
		} else {
			r.errAt(e.File, e.Node, cAllocCall, r.Entities[e.Target].Name)
		}
	case EdgeMutateCaller:
		r.errAt(e.File, e.Node, cImpureMutation, r.exprName(e.File, e.Node))
	case EdgeUnsafe:
		r.errAt(e.File, e.Node, cImpureUnsafe)
	case EdgeAlloc:
		switch {
		case e.Why == 1:
			r.errAt(e.File, e.Node, cAllocInterpolation)
		case e.Why == whyVariadic:
			if _, lit := r.arrayLiteralAt(e.File, e.Node); !lit {
				r.errAt(e.File, e.Node, cAllocVariadic)
			}
		case e.Why == whyBind:
			r.errAt(e.File, e.Node, cAllocBind, r.Entities[e.Target].Name)
		case e.Why == whyWitnessBind:
			r.errAt(e.File, e.Node, cAllocBindWitness, r.implName(e.Target))
		case e.Why == whyBuild || e.Why == whySharedValue:
			r.errAt(e.File, e.Node, cAllocConstruct, r.TypeString(e.Type))
		case e.Why == whyEntryBox:
			r.errAt(e.File, e.Node, cAllocFnValueResult, r.Entities[e.Target].Name, r.TypeString(e.Type), r.Entities[e.Target].Name)
		case e.Why == whyDynamicResult || e.Why == whyWitnessResult:
			r.errAt(e.File, e.Node, cAllocCallResultBox, r.TypeString(e.Type))
		case directCrossWhy(e.Why) || e.Why == whyWitnessCross:
			r.errAt(e.File, e.Node, cAllocDirectCross, r.TypeString(e.Type))
		case scalarCodes[e.Why].Num != "":
			r.errAt(e.File, e.Node, scalarCodes[e.Why], r.TypeString(e.Type))
		case copyWhy(e.Why):
			r.errAt(e.File, e.Node, cAllocCopy, r.TypeString(e.Type))
		case e.Type != 0:
			r.errAt(e.File, e.Node, cAllocWiden, r.TypeString(e.From), r.TypeString(e.Type))
		default:
			r.errAt(e.File, e.Node, cAllocCall, r.exprName(e.File, e.Node))
		}
	case EdgeDrop:
		if pure {
			r.errAt(e.File, e.Node, cImpureDrop, r.TypeString(e.Type))
		} else {
			r.errAt(e.File, e.Node, cAllocDrop, r.TypeString(e.Type))
		}
	}
}

func (r *Result) exprName(f FileID, n syntax.NodeID) string {
	t := r.tree(f)
	if text, ok := syntax.ArrayLiteralText(t, n); ok {
		return text
	}
	for t.Kind(n) == syntax.CallExpr || t.Kind(n) == syntax.WsCallExpr {
		n = t.View(n).AsCallLike().Callee().ID()
	}
	sp := t.Span(n)
	src := t.File.Src
	if int(sp.End) > len(src) || sp.Start >= sp.End {
		return "this expression"
	}
	return string(src[sp.Start:sp.End])
}

// The directive is the author's word that the unsafe blocks are pure.
func (r *Result) pureTrustsUnsafe(id EntityID, e EffectEdge) bool {
	return r.Entities[id].Kind == EntFn && r.Fn(id).UnsafePure && (e.Kind == EdgeUnsafe || e.InUnsafe)
}

// pureIsMutationContract exempts a std body's own parameter mutation from its
// declared `pure` check; the mutation still reaches callers through MutOnly.
func (r *Result) pureIsMutationContract(id EntityID, e EffectEdge) bool {
	if !r.Packages[r.Entities[id].Pkg].Std {
		return false
	}
	switch e.Kind {
	case EdgeMutateCaller:
		return true
	case EdgeCall, EdgeKnownCall, EdgeWitness:
		return r.summary(e.Target).MutOnly
	}
	return false
}

// closureContractErr drops the pure-only help from a closure contract error of another modifier.
func (r *Result) closureContractErr(e EffectEdge, mod, why any) {
	d, ok := r.diagAt(e.File, e.Node, cClosureContract, mod, why)
	if !ok {
		return
	}
	if mod != modName(EffPure) {
		d.Help = nil
	}
	r.emitDiag(e.File, d)
}
