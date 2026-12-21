package sem

import "kigumi/internal/compiler/syntax"

func (c *checker) synthString(n syntax.NodeID) TypeID {
	c.warnBareInterpolation(n)
	parts := c.t.StringParts(n)
	interpolated := false
	for _, p := range parts {
		if p.Expr == 0 {
			continue
		}
		interpolated = true
		t := c.readThrough(c.vars.resolve(c.synthRead(p.Expr)))
		if !c.replaying && c.vars.containsOpenKeep(t) && !c.vars.pendingIntLocal(t) {
			c.deferredInterp = append(c.deferredInterp, p.Expr)
			continue
		}
		c.checkInterpType(p.Expr, t)
	}
	if interpolated {
		c.edge(EffectEdge{Kind: EdgeAlloc, Node: n, Why: 1})
		c.info.Calls[n] = CallInfo{Kind: CallInterp}
	}
	return TyString
}

func (c *checker) checkInterpType(expr syntax.NodeID, t TypeID) {
	tt := c.r.Types
	switch {
	case t == TyPoison, t == TyString, t == TyChar, t == TyBool, tt.IsNumeric(t), c.vars.pendingLiteral(t), c.vars.pendingIntLocal(t):
	case tt.Kind(t) == KUntyped:
		c.adopt(c.literalNode(expr), defaultOf(t))
	default:
		c.errAtHelp(expr, c.displayHelp(expr, t), cInterpolationType, t)
	}
}

func (c *checker) resolveDeferredInterps() {
	for _, expr := range c.deferredInterp {
		c.checkInterpType(expr, c.readThrough(c.vars.resolve(c.info.Types[expr])))
	}
	c.deferredInterp = nil
}

func (c *checker) synthShell(n syntax.NodeID) TypeID {
	plan := c.r.langItem(c.f, n, "Plan")
	c.shellInterps(c.t.View(n).AsShellLit().Plan().ID())
	if plan == 0 {
		return TyPoison
	}
	return c.r.Types.Named(plan, nil)
}

func (c *checker) shellInterps(n syntax.NodeID) {
	if n == 0 {
		return
	}
	switch v := c.t.View(n); v.Kind() {
	case syntax.ShellWord:
		word := v.AsShellWord()
		for part := range word.Views() {
			c.shellInterp(part, word.Len() == 1)
		}
	case syntax.ShellRedirect:
		for part := range v.AsShellRedirect().Target().Views() {
			c.shellInterp(part, false)
		}
	default:
		for ch := range v.Children() {
			c.shellInterps(ch.ID())
		}
	}
}

func (c *checker) shellInterp(part syntax.View, splice bool) {
	if part.Kind() != syntax.ShellInterp {
		return
	}
	e := part.AsShellInterp().Expr().ID()
	t := c.vars.resolve(c.synth(e))
	if elem, ok := c.r.arrayElem(t); ok && elem == TyString {
		if !splice {
			c.errAtHelp(e, "write an unquoted argument as `$\"cmd ${args}\"`; use one path as a redirection target", cShellSplicePosition)
		}
		return
	}
	tt := c.r.Types
	switch {
	case t == TyPoison, t == TyString, tt.IsInteger(t), c.vars.pendingIntLocal(t), c.shellArgTextType(t):
	case tt.Kind(t) == KUntyped && t == TyUntypedInt:
		c.adopt(c.literalNode(e), TyI64)
	default:
		c.errAtHelp(e, "use a String, integer, path.Path or os.OsString; splice an Array[String] as `$\"cmd ${args}\"`", cShellInterpType, t)
	}
}

// shellArgTextType reports a std type with a standard shell interpolation:
// `path.Path` and `os.OsString` each interpolate into a shell word as their text.
// The conversion itself is inserted by mir/build when it lowers the literal.
func (c *checker) shellArgTextType(t TypeID) bool {
	tt := c.r.Types
	if tt.Kind(t) != KNamed {
		return false
	}
	ent := tt.Node(t).Ent
	if ent == 0 {
		return false
	}
	e := c.r.Entity(ent)
	pkg := c.r.Packages[e.Pkg].Path
	return (pkg == "std/path" && e.Name == "Path") || (pkg == "std/os" && e.Name == "OsString")
}

func (c *checker) synthComptime(n syntax.NodeID) TypeID {
	inner := c.t.View(n).AsComptime().Body().ID()
	// A comptime block is an explicit compile-time requirement, so its contents
	// stay strictly evaluated even where the surrounding branch is unreachable.
	savedDead := c.dead
	c.dead = 0
	if !c.constShaped(inner) {
		t := c.synthComptimeBlock(n, inner)
		c.dead = savedDead
		return t
	}
	v, ok := c.r.evalConst(c.f, inner)
	c.dead = savedDead
	if !ok {
		return TyPoison
	}
	if v.Kind == constInt || v.Kind == constFloat || v.Kind == constBool || v.Kind == constString {
		c.info.Literals[n] = v
		c.info.Literals[inner] = v
	}
	return c.setType(inner, c.r.untypedOf(v))
}

// Anything else runs in the comptime sandbox.
func (c *checker) constShaped(n syntax.NodeID) bool {
	switch v := c.t.View(n); v.Kind() {
	case syntax.IntLit, syntax.FloatLit, syntax.BoolLit, syntax.CharLit, syntax.StringLit, syntax.ByteStringLit, syntax.Ident, syntax.MemberExpr:
		return true
	case syntax.Paren:
		return c.constShaped(v.AsParen().Inner().ID())
	case syntax.Unary:
		return c.constShaped(v.AsUnary().Operand().ID())
	case syntax.Binary:
		return c.constShaped(v.AsBinary().Left().ID()) && c.constShaped(v.AsBinary().Right().ID())
	}
	return false
}

func (c *checker) synthAllocator(n syntax.NodeID, want TypeID) TypeID {
	alloc := c.t.View(n).AsAllocator()
	scopeType := c.vars.resolve(c.synth(alloc.Scope().ID()))
	if item := c.r.langItem(c.f, n, "AllocatorScope"); item != 0 && scopeType != TyPoison {
		if scopeType != c.r.Types.Named(item, nil) {
			c.errAt(alloc.Scope().ID(), cAllocatorScopeType, scopeType)
		}
	}
	c.finishExpr()
	c.r.allocBlocks = append(c.r.allocBlocks, allocBlock{file: c.f, body: alloc.Body().ID()})
	c.allocDepth++
	t := c.check(alloc.Body().ID(), want)
	c.allocDepth--
	return t
}

// finishExpr marks a sub-expression (condition, iterable, scrutinee) as its own full expression.
func (c *checker) finishExpr() {}

// The effects pass reads the EntContract entity created here.
func (c *checker) synthContract(n syntax.NodeID, want TypeID) TypeID {
	contract := c.t.View(n).AsContract()
	id := c.r.newEntity(Entity{Kind: EntContract, Name: "contract", Pkg: c.pkg, File: c.f, Node: n, Parent: c.fn})
	c.r.Entities[id].Detail = c.r.addFn(FnInfo{Declared: Effects(contract.Mods()), Body: contract.Body().ID()})
	c.localEdgeFns = append(c.localEdgeFns, id)
	c.info.Defs[n] = id
	saved := c.edges
	var edges []EffectEdge
	c.edges = &edges
	savedLocals := c.locals
	c.locals = nil
	savedConsumed, savedBranch := c.consumed, c.branch
	c.consumed, c.branch = consumeLog{}, 0
	c.contracts = append(c.contracts, Effects(contract.Mods()))
	t := c.check(contract.Body().ID(), want)
	c.contracts = c.contracts[:len(c.contracts)-1]
	c.dropsAtScopeExit(nil)
	c.edges = saved
	c.locals = savedLocals
	c.consumed, c.branch = savedConsumed, savedBranch
	c.r.Fn(id).Edges = edges
	c.edge(EffectEdge{Kind: EdgeCall, Target: id, Node: n})
	return t
}

func (c *checker) synthOptMember(n syntax.NodeID) TypeID {
	member := c.t.View(n).AsOptMember()
	base := c.vars.resolve(c.synthPlace(member.Base().ID()))
	c.rejectJoinBase(member.Base().ID())
	if c.isResultOperand(base) {
		return c.resultChainOn(n, n)
	}
	if bn := c.r.Types.Node(base); bn.Kind == KRef {
		if _, isOpt := c.r.Types.IsOption(c.vars.resolve(bn.Elem)); isOpt {
			return c.optChainOn(n, n, base)
		}
	}
	elem, ok := c.r.Types.IsOption(base)
	if !ok {
		if base != TyPoison {
			c.errAt(n, cOptMemberNotOption, base)
		}
		return TyPoison
	}
	t := c.memberOn(n, member.Base().ID(), elem, member.Member().Text())
	if t == TyPoison {
		return TyPoison
	}
	if (c.isPlace(member.Base().ID()) || c.pathMode(member.Base().ID()).borrowed()) && !c.isCopyType(elem) && c.rejectOptFieldValue(n, member.Base().ID(), member.Member().Text(), t) {
		return TyPoison
	}
	if c.rejectBorrowedOptField(n, elem, t) {
		return TyPoison
	}
	c.buildEdge(n, c.r.Types.Option(t))
	return c.r.Types.Option(t)
}
