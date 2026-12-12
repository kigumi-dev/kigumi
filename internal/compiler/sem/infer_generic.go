package sem

import "kigumi/internal/compiler/syntax"

func (c *checker) hintFnParams(own []EntityID, inst []TypeID, subst map[EntityID]TypeID) {
	for i, p := range own {
		idx, ok := c.vars.index(inst[i])
		if !ok {
			continue
		}
		for _, con := range c.r.typeParam(p).Constraints {
			if con.Kind == CFn || con.Kind == CFnMut || con.Kind == CFnOnce {
				c.vars.hint[idx] = c.r.Types.Subst(con.Type, subst)
			}
		}
	}
}

// instantiateFn returns bad=true when the explicit type argument count was
// wrong, so own's instantiation is made up.
func (c *checker) instantiateFn(n syntax.NodeID, fn EntityID, typeArgs []TypeID, recv TypeID) (TypeID, []TypeID, bool) {
	info := c.r.Fn(fn)
	tt := c.r.Types
	subst, own := c.ownerSubst(fn, recv)
	if len(info.RecvParams) > 0 && len(own) < len(info.TypeParams) {
		var recvArgs []TypeID
		for _, p := range info.TypeParams[:len(info.TypeParams)-len(own)] {
			if t, ok := subst[p]; ok {
				recvArgs = append(recvArgs, t)
			}
		}
		c.deferConstraints(n, info.RecvParams, recvArgs, subst)
	}
	bad := false
	c.explicit = nil
	if len(typeArgs) > len(own) {
		c.errAt(n, cTypeArgCount, c.r.Entities[fn].Name, len(own), plural(len(own)), len(typeArgs))
		typeArgs = nil
		bad = true
	}
	var inst []TypeID
	for i, p := range own {
		var t TypeID
		switch {
		case i < len(typeArgs):
			t = typeArgs[i]
		case bad:
			t = TyPoison
		case c.r.typeParam(p).IsLifetime:
			t = c.freshLifetime(n, p)
		default:
			t = c.vars.fresh(n, c.r.Entities[p].Name)
		}
		subst[p] = t
		inst = append(inst, t)
		if i < len(typeArgs) && !bad {
			c.explicit = append(c.explicit, explicitArg{c.r.Entities[p].Name, t})
		} else if len(typeArgs) > 0 && !bad && !c.r.typeParam(p).IsLifetime {
			c.vars.note(t, "the remaining type arguments of `"+c.r.Entities[fn].Name+"["+c.typeArgsText(typeArgs)+"]` or an annotation")
		}
	}
	if len(inst) > 0 && !bad {
		c.r.Instances[fn] = append(c.r.Instances[fn], Instance{Args: inst, File: c.f, Node: n, In: c.fn})
		c.deferConstraints(n, own, inst, subst)
		c.hintFnParams(own, inst, subst)
	}
	c.noteInstSite(n, fn, len(own), subst)
	return tt.Subst(info.Sig, subst), inst, bad
}

// fnItemAt resolves the fn item a value expression names, looking through
// argument wrappers and parentheses; inner is the node the item's use is
// recorded on.
func (c *checker) fnItemAt(n syntax.NodeID) (item EntityID, inner syntax.NodeID, ok bool) {
	inner = c.t.Unparen(c.t.View(n).ArgValue().ID())
	item = c.info.Uses[inner]
	return item, inner, item != 0 && c.r.Entities[item].Kind == EntFn
}

// genericFnItemCallable reports whether n is a generic fn item (not yet
// resolved to a fixed signature) being matched against a callable type.
func (c *checker) genericFnItemCallable(n syntax.NodeID) (EntityID, bool) {
	item, _, ok := c.fnItemAt(n)
	if !ok || len(c.ownGenerics(item)) == 0 {
		return 0, false
	}
	return item, true
}

// A bare type parameter never adopts a `&T` slot's referent: the item's body expects an owned parameter.
func (c *checker) coerceGenericFnItem(n syntax.NodeID, item EntityID, got, want TypeID) bool {
	_, inner, _ := c.fnItemAt(n)
	var fresh []TypeID
	for i := len(c.r.Instances[item]) - 1; i >= 0; i-- {
		if c.r.Instances[item][i].Node == inner {
			fresh = c.r.Instances[item][i].Args
			break
		}
	}
	tt := c.r.Types
	g, w := tt.Node(got), tt.Node(want)
	if fresh == nil || len(g.Args) != len(w.Args) || g.Flags&fnVariadic != w.Flags&fnVariadic ||
		(g.Flags^w.Flags)&uint16(EffUnsafe) != 0 {
		return false
	}
	mark := c.vars.mark()
	fit := &eraseFit{v: c.vars, lenient: true}
	if !fit.params(g, w, erasePos{pos: true, provable: true}) {
		c.vars.rollback(mark)
		return false
	}
	for _, f := range fresh {
		if tt.Kind(c.vars.resolve(f)) == KRef {
			// Poison instead of unifying g.Elem/w.Elem: a rejected `&T` must not leak into the caller's U.
			c.vars.poison(w.Elem)
			c.errAt(n, cGenericCallableBorrow, c.r.Entities[item].Name)
			return true
		}
	}
	if !fit.walk(g.Elem, w.Elem, erasePos{pos: true, provable: true, results: 1}) {
		c.vars.rollback(mark)
		return false
	}
	c.refScopeContract(n, got, want)
	if i, ok := c.firstEscapeMismatch(got, want); ok {
		c.errAt(n, cEscapingCoerce, c.typeText(got), i+1, c.typeText(want))
		return true
	}
	// A generic item's declared flags can promise `pure` while its body calls
	// a `pure?` field or witness whose effect is only known here, so always
	// re-check the deferral at the erasure site.
	if need := Effects(w.Flags) & (EffPure | EffNoalloc); need != 0 {
		c.edge(EffectEdge{Kind: EdgeContract, Target: item, Mods: need, Node: n})
	}
	c.noteNoallocErase(n, want)
	return true
}

func (c *checker) typeArgsText(ts []TypeID) string {
	out := ""
	for i, t := range ts {
		if i > 0 {
			out += ", "
		}
		out += c.r.TypeString(t)
	}
	return out
}

// explicitHelp names the type argument list as the source of the expected type of a mismatched argument.
func (c *checker) explicitHelp(want, got TypeID) string {
	for _, e := range c.active {
		if e.typ == want && want != TyPoison {
			return "`" + e.name + "` is `" + c.r.TypeString(want) + "` from the type argument list; the argument has type `" + c.r.TypeString(c.vars.defaulted(got)) + "`"
		}
	}
	return ""
}
