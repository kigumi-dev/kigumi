package sem

import (
	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/token"
)

func (c *checker) synthBlock(n syntax.NodeID, want TypeID) TypeID {
	saved := c.scope
	c.pushScope(ScopeBlock, n)
	c.openBlock()
	savedFirst, savedTouched, savedClosures := c.vars.first, c.touchedBase, c.closureBase
	c.vars.first, c.touchedBase, c.closureBase = c.vars.count(), len(c.touched), len(c.closures)
	defer func() { c.vars.first, c.touchedBase, c.closureBase = savedFirst, savedTouched, savedClosures }()
	stmts := c.t.List(n)
	result := TyUnit
	dead := false
	tailValue := false
	for i, s := range stmts.EnumerateIDs() {
		last := i == stmts.Len()-1
		if dead {
			c.r.errAt(c.f, s, cUnreachableCode)
			dead = false
		}
		if last && c.t.Kind(s) == syntax.ExprStmt && want != TyUnit && !c.unitTail(c.t.View(s).AsExprStmt().Expr().ID()) {
			e := c.t.View(s).AsExprStmt().Expr().ID()
			if want == 0 && c.stmtPos == n {
				c.stmtPos = e
			}
			c.openStmts++
			c.beginStmt()
			result = c.checkTail(n, e, want)
			c.endStmt()
			c.openStmts--
			c.setType(s, result)
			tailValue = true
			break
		}
		t := c.stmt(s)
		if c.vars.resolve(t) == TyNever || c.divergingLet(s) {
			dead = true
			result = TyNever
		}
	}
	c.closeBlock()
	c.popScope(saved)
	if want != 0 && !tailValue && result != TyNever {
		result = c.coerce(n, TyUnit, want)
	}
	return result
}

// unitTail excludes a bare `for { }` loop: its break
// values may give it a real type.
func (c *checker) unitTail(e syntax.NodeID) bool {
	switch c.t.Kind(e) {
	case syntax.IfExpr:
		return ifExpr(c.t, e).Else == 0
	case syntax.IfLetExpr:
		return ifLet(c.t, e).Else == 0
	case syntax.ForExpr:
		s := forExpr(c.t, e)
		return s.Pattern != 0 || s.Head != 0
	}
	return false
}

func (c *checker) condition(n syntax.NodeID) {
	saved := c.scope
	c.condFacts(n)
	c.scope = saved
}

func (c *checker) synthIf(n syntax.NodeID, want TypeID) TypeID {
	s := ifExpr(c.t, n)
	valuePos := c.stmtPos != n
	saved := c.scope
	entry := c.snapshotFacts()
	c.pushScope(ScopeArm, n)
	pos, neg := c.condFacts(s.Cond)
	c.addFacts(pos)
	postCond := c.snapshotFacts()
	once := c.onceBegin()
	cond, condKnown := c.knownBool(s.Cond)
	thenDead := condKnown && !cond
	if thenDead {
		c.dead++
	}
	then := c.checkBranch(n, s.Then, want, valuePos)
	if thenDead {
		c.dead--
	}
	c.onceArm(once, then)
	thenFacts := c.snapshotFacts()
	c.popScope(saved)
	c.facts = append(survivingFacts(entry, postCond), neg...)
	if s.Else == 0 {
		c.onceEnd(once, true)
		c.joinBranches(then, thenFacts, TyUnit, c.facts)
		if want != TyUnit && (want != 0 || valuePos) {
			c.errAt(n, cIfValueNeedsElse)
			return TyPoison
		}
		return TyUnit
	}
	elseDead := condKnown && cond
	if elseDead {
		c.dead++
	}
	els := c.checkBranch(n, s.Else, want, valuePos)
	if elseDead {
		c.dead--
	}
	c.onceEnd(once, false)
	c.joinBranches(then, thenFacts, els, c.snapshotFacts())
	return c.branchResult(want, valuePos, []syntax.NodeID{s.Then, s.Else}, []TypeID{then, els})
}

// knownBool reports a condition whose value is fixed at compile time: a Bool literal, a folded
// literal comparison, `!` of one, a `&&`/`||` chain of them, or a const Bool. The check
// synthesizes nothing, so callers must run it after the condition is typed.
func (c *checker) knownBool(n syntax.NodeID) (bool, bool) {
	n = c.t.Unparen(n)
	switch c.t.Kind(n) {
	case syntax.BoolLit:
		return c.t.View(n).Tok().Kind() == token.KwTrue, true
	case syntax.Unary:
		u := c.t.View(n).AsUnary()
		if u.Op().Kind() != token.Bang {
			break
		}
		if v, ok := c.knownBool(u.Operand().ID()); ok {
			return !v, true
		}
	case syntax.Ident:
		if ent := c.info.Uses[n]; ent != 0 && c.r.Entities[ent].Kind == EntConst {
			if v := c.r.constInfo(ent).Value; v.Kind == constBool {
				return v.Bool, true
			}
		}
	case syntax.Binary:
		b := c.t.View(n).AsBinary()
		switch b.Op().Kind() {
		case token.AndAnd:
			if v, ok := c.knownBool(b.Left().ID()); ok {
				if !v {
					return false, true
				}
				return c.knownBool(b.Right().ID())
			}
		case token.OrOr:
			if v, ok := c.knownBool(b.Left().ID()); ok {
				if v {
					return true, true
				}
				return c.knownBool(b.Right().ID())
			}
		}
	}
	if v, ok := c.info.Literals[n]; ok && v.Kind == constBool {
		return v.Bool, true
	}
	return false, false
}

// checkBranch: in statement position the body is a statement too, so an
// else-less `if` at its tail is fine.
func (c *checker) checkBranch(n, body syntax.NodeID, want TypeID, valuePos bool) TypeID {
	if !valuePos && want == 0 {
		c.stmtPos = body
	}
	c.branch++
	t := c.checkTail(n, body, want)
	c.branch--
	if !valuePos && want == 0 && c.discardsMoveOnly(c.vars.resolve(t)) {
		c.reportUnused(c.branchValue(body), t)
		return TyPoison
	}
	return t
}

func (c *checker) branchResult(want TypeID, valuePos bool, nodes []syntax.NodeID, types []TypeID) TypeID {
	if want != 0 {
		return want
	}
	if valuePos {
		return c.merge(nodes, types)
	}
	for _, t := range types {
		if c.vars.resolve(t) != TyNever {
			return TyUnit
		}
	}
	return TyNever
}

// synthIfLet implements `if let`: a guard may reject a matched
// pattern, so its negative fact carries past the statement only without one.
func (c *checker) synthIfLet(n syntax.NodeID, want TypeID) TypeID {
	s := ifLet(c.t, n)
	valuePos := c.stmtPos != n
	init := c.synth(s.Init)
	if c.r.Types.Kind(c.vars.resolve(init)) == KUntyped {
		init = c.adopt(c.literalNode(s.Init), defaultOf(c.vars.resolve(init)))
	}
	place := c.factPlace(s.Init)
	saved := c.scope
	entry := c.snapshotFacts()
	c.pushScope(ScopeArm, n)
	c.checkPatternOn(s.Pattern, s.Init, init, s.Flags&syntax.FlagMut != 0, c.scope)
	c.taintPatternBindings(s.Pattern, c.restrictedAliasOf(s.Init))
	if c.pathMode(s.Init) == pathTemp {
		before := len(*c.edges)
		c.dropUnboundPattern(s.Pattern, c.scrutineeOf(init))
		if len(*c.edges) == before && !c.irrefutable(s.Pattern, init) {
			c.dropTemporary(s.Init, c.scrutineeOf(init))
		}
	}
	pos, neg := c.patternFacts(s.Pattern, place)
	c.addFacts(pos)
	var postCond []NarrowFact
	if s.Guard != 0 {
		c.branch++
		gp, _ := c.condFacts(s.Guard)
		c.branch--
		c.addFacts(gp)
		postCond = c.snapshotFacts()
		neg = nil
	}
	once := c.onceBegin()
	then := c.checkBranch(n, s.Then, want, valuePos)
	c.onceArm(once, then)
	thenFacts := c.snapshotFacts()
	c.popScope(saved)
	if s.Guard != 0 {
		c.facts = append(survivingFacts(entry, postCond), neg...)
	} else {
		c.facts = append(entry, neg...)
	}
	if s.Else == 0 {
		c.onceEnd(once, true)
		c.joinBranches(then, thenFacts, TyUnit, c.facts)
		if want != TyUnit && (want != 0 || valuePos) {
			c.errAt(n, cIfValueNeedsElse)
			return TyPoison
		}
		return TyUnit
	}
	els := c.checkBranch(n, s.Else, want, valuePos)
	c.onceArm(once, els)
	c.onceEnd(once, false)
	c.joinBranches(then, thenFacts, els, c.snapshotFacts())
	return c.branchResult(want, valuePos, []syntax.NodeID{s.Then, s.Else}, []TypeID{then, els})
}

func (c *checker) branchValue(body syntax.NodeID) syntax.NodeID {
	for c.t.Kind(body) == syntax.Block {
		stmts := c.t.List(body)
		if stmts.Len() == 0 || stmts.At(stmts.Len()-1).Kind() != syntax.ExprStmt {
			break
		}
		body = stmts.At(stmts.Len() - 1).AsExprStmt().Expr().ID()
	}
	return body
}

func (c *checker) divergingLet(s syntax.NodeID) bool {
	if c.t.Kind(s) != syntax.LetStmt {
		return false
	}
	init := letStmt(c.t, s).Init
	return init != 0 && c.vars.resolve(c.info.Types[init]) == TyNever
}
