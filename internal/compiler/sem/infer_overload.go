package sem

import (
	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/token"
)

// Returns 0 after reporting on failure.
func (c *checker) pickOverload(n syntax.NodeID, set OverloadSetID, args []syntax.NodeID, recv, want TypeID) EntityID {
	m, _ := c.pickOverloadOrDefer(n, set, args, recv, want, false)
	return m
}

// pickOverloadOrDefer reports deferred=true when an open inferred local may still change which candidate matches.
func (c *checker) pickOverloadOrDefer(n syntax.NodeID, set OverloadSetID, args []syntax.NodeID, recv, want TypeID, allowDefer bool) (EntityID, bool) {
	os := &c.r.Overloads[set]
	named := c.hasNamedArg(args)
	var cands []EntityID
	for _, m := range c.visibleMembersFor(recv, set) {
		if c.r.Entities[m].Flags&EfPoison == 0 && c.r.visibleFrom(c.r.Entities[m].Vis, c.pkg) && c.arityFits(m, args) {
			cands = append(cands, m)
		}
	}
	switch len(cands) {
	case 0:
		c.errAt(n, cCallArity, os.Name, c.arityList(os.Members), "s", len(args))
		c.synthArgs(args)
		return 0, false
	case 1:
		return cands[0], false
	}
	if c.lambdaNeedsAnnot(args) {
		c.errAt(n, cOverloadLambdaAnnot, os.Name)
		c.synthArgs(nonLambda(c.t, args))
		return 0, false
	}
	if allowDefer && !c.replaying && c.overloadNeedsDefer(args, recv) {
		return 0, true
	}
	shapesFor, cleanup := c.overloadShapes(args, named)
	defer cleanup()
	var exact, generic []EntityID
	for _, m := range cands {
		if len(c.ownGenerics(m)) > 0 {
			generic = append(generic, m)
		} else if c.trialMatch(m, recv, shapesFor(m)) {
			exact = append(exact, m)
		}
	}
	if len(exact) > 1 {
		exact = preferFixed(c, exact)
	}
	if len(exact) == 0 {
		for _, m := range generic {
			if c.trialMatch(m, recv, shapesFor(m)) {
				exact = append(exact, m)
			}
		}
	}
	if !named {
		exact = c.literalChoice(exact, cands, args, recv, want, shapesFor(0))
	}
	switch len(exact) {
	case 1:
		return exact[0], false
	case 0:
		c.errAt(n, cOverloadNoMatch, os.Name, c.typesText(shapesFor(cands[0])), c.sigList(cands))
	default:
		for _, m := range exact {
			c.r.noteMemberImport(c.f, m)
		}
		c.errOverloadAmbiguous(n, os.Name, exact, len(args))
	}
	for _, a := range args {
		if _, ok := c.literalTree(a); ok {
			c.synth(a)
		}
	}
	return 0, false
}

func (c *checker) arityFits(m EntityID, args []syntax.NodeID) bool {
	if c.hasNamedArg(args) {
		return c.namedArgsFit(m, args)
	}
	sig := c.r.Types.Node(c.r.Fn(m).Sig)
	if sig.Flags&fnVariadic == 0 {
		return len(args) >= c.requiredParams(c.r.Fn(m).Params, len(sig.Args)) && len(args) <= len(sig.Args)
	}
	return len(args) >= len(sig.Args)-1
}

func (c *checker) arityList(members []EntityID) string {
	out := ""
	seen := map[string]bool{}
	for _, m := range members {
		sig := c.r.Types.Node(c.r.Fn(m).Sig)
		item := itoa(len(sig.Args))
		if sig.Flags&fnVariadic != 0 {
			item = "at least " + itoa(len(sig.Args)-1)
		}
		if seen[item] {
			continue
		}
		seen[item] = true
		if out != "" {
			out += " or "
		}
		out += item
	}
	return out
}

func (c *checker) lambdaNeedsAnnot(args []syntax.NodeID) bool {
	for _, a := range args {
		if c.t.Kind(a) == syntax.NamedArg {
			a = c.t.View(a).AsNamedArg().Value().ID()
		}
		if c.t.Kind(a) != syntax.Lambda {
			continue
		}
		for p := range c.t.View(a).AsLambda().Params().IDs() {
			if param(c.t, p).Type == 0 {
				return true
			}
		}
	}
	return false
}

func nonLambda(t *syntax.Tree, args []syntax.NodeID) []syntax.NodeID {
	var out []syntax.NodeID
	for _, a := range args {
		if t.Kind(a) != syntax.Lambda {
			out = append(out, a)
		}
	}
	return out
}

// Lambdas get an open return type (a fresh var) for the trial match.
func (c *checker) argShapes(args []syntax.NodeID) ([]TypeID, []TypeID) {
	tt := c.r.Types
	var out, trial []TypeID
	for _, a := range args {
		if a == 0 {
			out = append(out, 0)
			continue
		}
		switch c.t.Kind(a) {
		case syntax.Lambda:
			var ps []TypeID
			for p := range c.t.View(a).AsLambda().Params().IDs() {
				ps = append(ps, c.resolveLocalType(param(c.t, p).Type))
			}
			ret := c.vars.fresh(a, "return")
			trial = append(trial, ret)
			out = append(out, tt.Fn(ps, ret, 0, false))
		case syntax.Spread:
			out = append(out, c.vars.resolve(c.synth(c.t.View(a).AsSpread().Value().ID())))
		default:
			if k, ok := c.literalTree(a); ok {
				out = append(out, defaultOf(k))
				continue
			}
			out = append(out, defaultOf(c.vars.resolve(c.synth(a))))
		}
	}
	return out, trial
}

// Trial unification: binds under m's own fresh type params, then rolls everything back.
func (c *checker) trialMatch(m EntityID, recv TypeID, shapes []TypeID) bool {
	tt := c.r.Types
	mark := c.vars.mark()
	start := c.vars.count()
	sig := tt.Node(c.trialSig(m, recv))
	ok := true
	fixed := len(sig.Args)
	variadic := sig.Flags&fnVariadic != 0
	if variadic {
		fixed--
	}
	for i, s := range shapes {
		if s == 0 {
			continue
		}
		param := sig.Args[min(i, len(sig.Args)-1)]
		if variadic && i >= fixed && !(i == len(shapes)-1 && tt.Kind(s) == KNamed && tt.Node(s).Ent == tt.arrayEnt && len(shapes) == fixed+1) {
			param = tt.Node(sig.Args[fixed]).Args[0]
		}
		if !c.vars.unify(s, param) {
			ok = false
			break
		}
	}
	c.vars.rollback(mark)
	c.vars.poisonFrom(start)
	return ok
}

func (c *checker) trialSig(m EntityID, recv TypeID) TypeID {
	sig := c.r.Fn(m).Sig
	if recv != 0 {
		sig = c.r.memberSig(recv, m)
	}
	subst := map[EntityID]TypeID{}
	for _, p := range c.ownGenerics(m) {
		subst[p] = c.vars.fresh(0, c.r.Entities[p].Name)
	}
	return c.r.Types.Subst(sig, subst)
}

// literalChoice lets untyped numeric literals take any numeric parameter they fit when the defaulted match fails or
// the expected type names another float width; ties prefer the literal's default (Int, then f64), so `math.sqrt(4)` is f64.
func (c *checker) literalChoice(exact, cands []EntityID, args []syntax.NodeID, recv, want TypeID, shapes []TypeID) []EntityID {
	flex := map[int]litArg{}
	for i, a := range args {
		if a == 0 {
			continue
		}
		lit := c.literalNode(a)
		if v, ok := c.info.Literals[lit]; ok && (v.Kind == constFloat || v.Kind == constInt) {
			flex[i] = litArg{node: lit, isInt: v.Kind == constInt}
		} else if k, ok := c.literalTree(a); ok {
			flex[i] = litArg{node: lit, isInt: k == TyUntypedInt, tree: true}
		}
	}
	tt := c.r.Types
	for _, m := range exact {
		if len(c.ownGenerics(m)) > 0 {
			return exact
		}
	}
	if len(flex) == 0 || len(exact) == 1 && (want == 0 || !tt.IsFloat(want) || tt.Node(c.r.Fn(exact[0]).Sig).Elem == want) {
		return exact
	}
	var alt []EntityID
	for _, m := range cands {
		if len(c.ownGenerics(m)) == 0 && c.trialMatchLiteral(m, recv, shapes, flex) {
			alt = append(alt, m)
		}
	}
	if want != 0 && tt.IsFloat(want) && len(alt) > 1 {
		var typed []EntityID
		for _, m := range alt {
			if tt.Node(c.r.Fn(m).Sig).Elem == want {
				typed = append(typed, m)
			}
		}
		alt = typed
	}
	if len(alt) > 1 {
		alt = c.closestToDefaults(alt, flex)
	}
	if len(alt) == 1 {
		return alt
	}
	return exact
}

// closestToDefaults keeps the candidates whose parameters for the literal arguments are nearest the literals' defaults.
func (c *checker) closestToDefaults(ms []EntityID, flex map[int]litArg) []EntityID {
	tt := c.r.Types
	rank := func(m EntityID) int {
		sig := tt.Node(c.r.Fn(m).Sig)
		total := 0
		for i, lit := range flex {
			p := sig.Args[i]
			isInt := lit.isInt
			switch {
			case isInt && p == TyI64, !isInt && p == TyF64:
			case isInt && p == TyF64:
				total++
			default:
				total += 2
			}
		}
		return total
	}
	best := -1
	var out []EntityID
	for _, m := range ms {
		switch r := rank(m); {
		case best < 0 || r < best:
			best, out = r, []EntityID{m}
		case r == best:
			out = append(out, m)
		}
	}
	return out
}

// trialMatchLiteral is trialMatch with the literal arguments in flex matching any numeric parameter they fit.
func (c *checker) trialMatchLiteral(m EntityID, recv TypeID, shapes []TypeID, flex map[int]litArg) bool {
	tt := c.r.Types
	sig := tt.Node(c.r.Fn(m).Sig)
	if recv != 0 {
		sig = tt.Node(c.r.memberSig(recv, m))
	}
	if sig.Flags&fnVariadic != 0 || len(shapes) > len(sig.Args) {
		return false
	}
	mark := c.vars.mark()
	start := c.vars.count()
	ok := true
	for i, s := range shapes {
		if s == 0 {
			continue
		}
		param := sig.Args[i]
		if lit, isLit := flex[i]; isLit {
			ok = tt.IsNumeric(param) && (lit.tree || c.fitsQuiet(lit.node, param))
		} else {
			ok = c.vars.unify(s, param)
		}
		if !ok {
			break
		}
	}
	c.vars.rollback(mark)
	c.vars.poisonFrom(start)
	return ok
}

// litArg is an argument that is a numeric literal, or an expression made only of them, which stays untyped until a candidate is chosen.
type litArg struct {
	node  syntax.NodeID
	isInt bool
	tree  bool
}

// literalTree reports a parenthesised or computed expression over numeric literals and its untyped kind; a plain literal is not one.
func (c *checker) literalTree(n syntax.NodeID) (TypeID, bool) {
	n = c.t.Unparen(n)
	if isNumericLiteral(c.t, n) {
		return 0, false
	}
	return c.literalTreeKind(n)
}

func (c *checker) literalTreeKind(n syntax.NodeID) (TypeID, bool) {
	n = c.t.Unparen(n)
	switch c.t.Kind(n) {
	case syntax.IntLit:
		return TyUntypedInt, true
	case syntax.FloatLit:
		return TyUntypedFloat, true
	case syntax.Unary:
		u := c.t.View(n).AsUnary()
		if u.Op().Kind() == token.Minus {
			return c.literalTreeKind(u.Operand().ID())
		}
	case syntax.Binary:
		b := c.t.View(n).AsBinary()
		switch b.Op().Kind() {
		case token.Plus, token.Minus, token.Star, token.Slash, token.Percent:
			l, lok := c.literalTreeKind(b.Left().ID())
			r, rok := c.literalTreeKind(b.Right().ID())
			if lok && rok {
				if l == TyUntypedFloat || r == TyUntypedFloat {
					return TyUntypedFloat, true
				}
				return TyUntypedInt, true
			}
		}
	}
	return 0, false
}
