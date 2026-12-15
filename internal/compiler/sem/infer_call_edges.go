package sem

import (
	"slices"

	"kigumi/internal/compiler/syntax"
)

// Each fn-typed arg contributes its own effects; a named edge only counts
// once the callee body is known to call that parameter.
func (c *checker) callbackEdges(n syntax.NodeID, from int, fn EntityID, sig TypeID, args []syntax.NodeID, subst map[EntityID]TypeID) {
	tt := c.r.Types
	params := tt.Node(sig).Args
	info := c.r.Fn(fn)
	offloaded := c.r.isOffloadingCallback(fn)
	for i, a := range args {
		if i >= len(params) {
			continue
		}
		declared := tt.Node(info.Sig).Args
		c.noteCallFlows(n, fn, declared, i, a)
		pt := c.vars.resolve(params[i])
		if tt.Kind(pt) == KIface {
			c.ifaceArgEdge(n, a, info, i)
			continue
		}
		if tt.Kind(pt) != KClosure && c.r.fnShapeOf(pt) == 0 {
			continue
		}
		var param EntityID
		if info.Body != 0 && i < len(info.Params) {
			param = info.Params[i]
		}
		at := c.vars.resolve(c.info.Types[a])
		if i >= len(declared) || tt.Kind(declared[i]) != KParam {
			c.refScopeContract(a, at, c.r.fnShapeOf(pt))
		}
		need, bound := c.fnBoundMods(fn, i)
		if bound != 0 {
			c.rejectFnItemBound(n, a, fn, i)
		}
		switch {
		case c.info.Uses[a] != 0 && c.r.Entities[c.info.Uses[a]].Kind == EntFn:
			tgt := c.info.Uses[a]
			c.edge(EffectEdge{Kind: EdgeCallback, Target: tgt, Param: param, Node: a, Offloaded: offloaded})
			c.fnBoundArgEdge(n, tgt, param)
			c.fnBoundContract(a, tgt, need)
		case tt.Kind(at) == KClosure:
			tgt := tt.Node(at).Ent
			c.edge(c.callbackLends(from, fn, EffectEdge{Kind: EdgeCallback, Target: tgt, Param: param, Node: a, Offloaded: offloaded}))
			c.fnBoundArgEdge(n, tgt, param)
			c.fnBoundContract(a, tgt, need)
		case c.localKnownFns(a) != nil:
			for _, tgt := range c.localKnownFns(a) {
				c.edge(c.callbackLends(from, fn, EffectEdge{Kind: EdgeCallback, Target: tgt, Param: param, Node: a, Offloaded: offloaded}))
				c.fnBoundArgEdge(n, tgt, param)
				c.fnBoundContract(a, tgt, need)
			}
		default:
			c.fnBoundValue(a, at, bound, need)
			c.stageFnFieldHandoff(n, a, param)
			if shape := c.r.fnShapeOf(at); shape != 0 {
				c.callbackEdge(n, a, Effects(tt.Node(shape).Flags), param, offloaded, false)
			}
		}
	}
}

// fnBoundArgEdge is ifaceArgEdge's counterpart for a Fn-bound parameter,
// keyed on the call node n rather than the argument's own node like EdgeCallback.
func (c *checker) fnBoundArgEdge(n syntax.NodeID, tgt, param EntityID) {
	if param == 0 {
		return
	}
	c.edge(EffectEdge{Kind: EdgeFnBoundArg, Target: tgt, Param: param, Node: n})
}

// ifaceArgEdge records which parameter an interface-typed argument binds,
// keyed at the call node n to match it back to that call's own EdgeCall.
func (c *checker) ifaceArgEdge(n, a syntax.NodeID, info *FnInfo, i int) {
	if info.Body == 0 || i >= len(info.Params) {
		return
	}
	src := c.info.Uses[a]
	if src == 0 {
		src = c.fieldChainEnt(a)
	}
	c.edge(EffectEdge{Kind: EdgeIfaceArg, Target: src, Param: info.Params[i], Node: n})
}

// When the value is a parameter of the enclosing function, that function
// becomes polymorphic in it instead of being blamed for its effects.
// invoked separates calling the value here from handing it to another callee.
func (c *checker) callbackEdge(n, expr syntax.NodeID, mods Effects, param EntityID, offloaded, invoked bool) {
	if p := c.polyParam(expr); p != 0 {
		c.deferToParam(p)
		// Param, when set, is the slot p was forwarded into; root-bridge
		// reachability needs that to tell forwarding from invoking.
		c.edge(EffectEdge{Kind: EdgeParamCall, Target: p, Param: param, Node: expr})
		c.fnBoundArgEdge(n, p, param)
		if invoked {
			c.rejectUnfixedSlot(expr, p)
		} else {
			c.noteOpaqueLend(p)
		}
		return
	}
	c.edge(EffectEdge{Kind: EdgeCallback, Mods: mods, Param: param, Node: expr, Offloaded: offloaded})
}

// rejectUnfixedSlot reports this body calling through a fn-typed parameter
// whose declared type fixes no effect: the call runs whatever the caller
// passed, which a `pure`/`noalloc` declaration denies. A `pure?` slot is the
// declared way to leave that to the caller, and std bodies are trusted
// contracts, so neither is rechecked here.
func (c *checker) rejectUnfixedSlot(n syntax.NodeID, p EntityID) {
	if c.r.Entities[p].Parent != c.fn || c.r.Entities[c.fn].Kind != EntFn {
		return
	}
	if c.r.Packages[c.r.Entities[c.fn].Pkg].Std {
		return
	}
	declared := c.r.Fn(c.fn).Declared & (EffPure | EffNoalloc)
	for _, mod := range []Effects{EffPure, EffNoalloc} {
		if declared&mod == 0 || c.r.slotFixesMod(p, mod) {
			continue
		}
		if mod == EffPure {
			c.errAt(n, cImpureCallback, c.r.Entities[p].Name)
		} else {
			c.errAt(n, cAllocCallback, c.r.Entities[p].Name)
		}
	}
}

// slotFixesMod reports whether a fn-typed value's declared shape promises mod;
// an effect-polymorphic shape leaves it to whoever binds the value.
func (r *Result) slotFixesMod(target EntityID, mod Effects) bool {
	shape := r.fnShapeOf(r.Entities[target].Type)
	if shape == 0 {
		return true
	}
	flags := r.Types.Node(shape).Flags
	if flags&fnEffectPoly != 0 {
		return true
	}
	return Effects(flags)&mod != 0
}

// A non-fn-typed p (from a record-typed parameter's field fact) has
// no matching argument slot in callbackEdges, so it's skipped here.
func (c *checker) deferToParam(p EntityID) {
	if c.r.fnShapeOf(c.r.Entities[p].Type) == 0 {
		return
	}
	info := c.r.Fn(c.r.Entities[p].Parent)
	if !slices.Contains(info.CalledParams, p) {
		info.CalledParams = append(info.CalledParams, p)
	}
}

// polyParam excludes closure parameters, which keep the declared-type rule.
func (c *checker) polyParam(expr syntax.NodeID) EntityID {
	for c.t.Kind(expr) == syntax.CallExpr || c.t.Kind(expr) == syntax.WsCallExpr {
		expr = c.t.View(expr).AsCallLike().Callee().ID()
	}
	p := c.info.Uses[expr]
	if alias, ok := c.paramAlias[p]; ok {
		p = alias
	}
	if p == 0 || c.r.Entities[p].Kind != EntParam || c.r.Entities[c.r.Entities[p].Parent].Kind != EntFn {
		return 0
	}
	return p
}

func (c *checker) abandonCall(sig TypeID, args []syntax.NodeID) TypeID {
	c.synthArgs(args)
	c.vars.poison(sig)
	return TyPoison
}

func (c *checker) variadicForm(args []syntax.NodeID, sig TypeID) VariadicForm {
	if c.r.Types.Node(sig).Flags&fnVariadic == 0 {
		return VariadicNone
	}
	if len(args) > 0 && c.t.Kind(args[len(args)-1]) == syntax.Spread {
		if len(args) > len(c.r.Types.Node(sig).Args) {
			c.r.langItem(c.f, args[len(args)-1], "joinOwned")
			return VariadicSpreadTail
		}
		return VariadicSpread
	}
	return VariadicElements
}

func (c *checker) localKnownFns(a syntax.NodeID) []EntityID {
	if c.t.Kind(a) != syntax.Ident {
		return nil
	}
	if ent := c.info.Uses[a]; ent == 0 || c.r.Entities[ent].Kind != EntLocal {
		return nil
	}
	return c.knownFnRefs(a)
}
