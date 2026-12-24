package sem

import (
	"maps"

	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/diag"
	"kigumi/internal/lang/token"
)

// stmt checks one statement and returns its type.
func (c *checker) stmt(n syntax.NodeID) TypeID {
	var t TypeID
	c.openStmts++
	c.beginStmt()
	defer func() { c.openStmts--; c.endStmt() }()
	c.noteTakeAtKill(n)
	switch c.t.Kind(n) {
	case syntax.LetStmt:
		c.letStmt(n)
		t = TyUnit
	case syntax.AssignStmt:
		c.assignStmt(n)
		t = TyUnit
	case syntax.ExprStmt:
		t = c.exprStmt(n)
	case syntax.DeferStmt, syntax.DeferFailStmt:
		c.cleanupStmt(n)
		t = TyUnit
	default:
		t = c.synth(n)
	}
	c.finishWith(c.openStmts > 1)
	c.setType(n, t)
	return t
}

func (c *checker) exprStmt(n syntax.NodeID) TypeID {
	e := c.t.View(n).AsExprStmt().Expr().ID()
	c.stmtPos = e
	t := c.vars.resolve(c.synth(e))
	if c.r.Types.Kind(t) == KUntyped {
		t = c.adopt(c.literalNode(e), defaultOf(t))
	}
	if _, _, ok := c.r.Types.IsResult(t); ok || c.discardsMoveOnly(t) {
		c.reportUnused(e, t)
		return TyPoison
	}
	if t == TyNever {
		return TyNever
	}
	if t != TyUnit && t != TyPoison {
		c.edge(EffectEdge{Kind: EdgeDrop, Type: t, Node: e})
		c.errAt(e, cUnusedValue, t)
	}
	return t
}

func (c *checker) reportUnused(e syntax.NodeID, t TypeID) {
	start := c.t.Span(e).Start
	c.errFix(e, diag.Fix{Title: "Discard with `_ =`", Loc: diag.At(c.t.File, token.Span{Start: start, End: start}), NewText: "_ = "}, cUnusedResult, t)
}

func (c *checker) discardsMoveOnly(t TypeID) bool {
	switch c.r.Types.Kind(t) {
	case KVar, KRef, KPoison, KUntyped, KParam, KIface, KClosure:
		return false
	}
	return !c.isCopyType(t) && c.r.mayHoldResource(t, map[TypeID]bool{})
}

func (c *checker) letStmt(n syntax.NodeID) {
	s := letStmt(c.t, n)
	var annotated TypeID
	if s.Type != 0 {
		annotated = c.resolveLocalType(s.Type)
	}
	var got TypeID
	if c.t.Kind(s.Pattern) == syntax.PatBind {
		c.markEraseSite(s.Init, siteLocal)
	}
	if annotated != 0 {
		got = c.checkAlias(s.Init, annotated, c.f, s.Type)
	} else {
		got = c.synth(s.Init)
		r := c.vars.resolve(got)
		switch {
		case c.r.Types.Kind(r) == KUntyped:
			if c.t.Kind(s.Pattern) == syntax.PatBind && r == TyUntypedInt && isNumericLiteral(c.t, c.t.Unparen(s.Init)) {
				got = c.newIntLocal(n, c.t.View(s.Pattern).Tok().Text(), s.Init)
			} else {
				got = c.adopt(c.literalNode(s.Init), defaultOf(r))
			}
		case c.t.Kind(s.Pattern) != syntax.PatBind:
			if b := c.t.Unparen(s.Init); c.t.Kind(b) == syntax.BorrowExpr {
				got = c.defaultBorrowedLiteral(b, got)
			}
		default:
			if b := c.t.Unparen(s.Init); c.t.Kind(b) == syntax.BorrowExpr {
				got = c.defaultBorrowedLiteral(b, got)
			}
		}
	}
	c.rejectTempBorrowLet(s.Init)
	if s.Else != 0 {
		c.letElse(n, s, got)
		return
	}
	mut := s.Flags&syntax.FlagMut != 0
	if c.t.Kind(s.Pattern) == syntax.PatBind {
		typ := got
		borrow := false
		switch {
		case annotated != 0:
			typ = annotated
		case c.pathMode(s.Init).borrowed() && !c.isCopyType(c.vars.resolve(got)) && c.r.Types.Kind(c.vars.resolve(got)) != KRef:
			typ, borrow = c.r.Types.Ref(c.vars.resolve(got), false), true
		}
		if !borrow {
			c.rejectFieldValue(s.Init)
		}
		if annotated == 0 {
			c.markLetInfer(typ)
		}
		c.info.Pats[s.Pattern] = PatInfo{Kind: PatBinding, Type: got, Borrow: borrow}
		c.noteLetBinding(c.declareLocal(s.Pattern, c.t.View(s.Pattern).Tok().Text(), typ, mut))
		c.noteIntegerOrigin(n, c.info.Defs[s.Pattern], s, typ)
		c.noteSliceView(c.info.Defs[s.Pattern], s.Init, borrow)
		c.setType(s.Pattern, typ)
		c.inheritScalarCopy(c.info.Defs[s.Pattern], s.Init)
		c.noteRefBacking(s.Init, c.info.Defs[s.Pattern], mut)
		// `let g = f` keeps a callback parameter's polymorphism: calls of g
		// count as calls of f.
		if p := c.polyParam(s.Init); p != 0 && !mut {
			c.paramAlias[c.info.Defs[s.Pattern]] = p
		}
		if !mut {
			if c.letInit == nil {
				c.letInit = map[EntityID]syntax.NodeID{}
			}
			c.letInit[c.info.Defs[s.Pattern]] = s.Init
			if w, ok := c.info.CoerceWitness[s.Init]; ok {
				c.r.localWitness[c.info.Defs[s.Pattern]] = w
			}
			c.trackKnownFn(s.Init, c.info.Defs[s.Pattern])
			c.recordLeaseAlias(s.Init, c.info.Defs[s.Pattern])
			c.trackFnFieldLocal(s.Init, c.info.Defs[s.Pattern])
			c.trackRefAlias(s.Init, c.info.Defs[s.Pattern])
			c.trackFnCopyAlias(s.Init, c.info.Defs[s.Pattern])
		} else if src := c.r.fnChainEnt(c.f, s.Init); src != 0 && c.r.concretePlace(src) {
			c.unionInto(c.info.Defs[s.Pattern], src, typ, s.Init)
			c.noteSoleElement(n, s.Init, c.info.Defs[s.Pattern])
		} else {
			c.notePlaceCopy(c.info.Defs[s.Pattern], src)
		}
		if mut {
			c.noteMutAlias(c.info.Defs[s.Pattern], s.Init)
		}
		c.noteHolderValue(c.info.Defs[s.Pattern], s.Init)
		c.noteMutHolder(c.info.Defs[s.Pattern], s.Init)
		// Unlike the local-wide tracking above this runs for `let mut` too:
		// recordFieldWrite keeps a field's own known set sound under reassignment.
		if c.t.Kind(s.Init) == syntax.RecordLit {
			c.recordKnownFieldFns(s.Init, c.info.Defs[s.Pattern])
		}
		// Unlike paramAlias this survives `mut`: the local can still hold the restricted value.
		if p := c.restrictedAliasOf(s.Init); p != 0 {
			c.escapeAlias[c.info.Defs[s.Pattern]] = p
		}
		if c.t.Kind(s.Init) == syntax.RecordLit {
			c.recordEffectFacts(s.Init, c.r.identPlace(c.info.Defs[s.Pattern]))
		}
		c.consumeWhole(s.Init)
		return
	}
	if c.t.Kind(s.Pattern) == syntax.PatWildcard {
		c.setType(s.Pattern, got)
		c.edge(EffectEdge{Kind: EdgeDrop, Type: got, Node: s.Init})
		c.consumeWhole(s.Init)
		return
	}
	c.held.patWhole = true
	c.letPattern = true
	pi := c.checkPatternOn(s.Pattern, s.Init, got, mut, c.scope)
	c.letPattern = false
	c.taintPatternBindings(s.Pattern, c.restrictedAliasOf(s.Init))
	// A destructuring `let` materializes its initializer in a temporary and
	// drops whatever the pattern does not bind when the statement ends.
	c.dropUnboundPattern(s.Pattern, c.scrutineeOf(got))
	if !c.irrefutable(s.Pattern, got) {
		c.errAt(s.Pattern, cPatternRefutable, c.witnessText(s.Pattern, got))
	}
	_ = pi
}

// letElse handles `let pat = e else { ... }`: bindings live after the
// statement and the else block must diverge.
func (c *checker) letElse(n syntax.NodeID, s letSlots, got TypeID) {
	saved := c.scope
	onceEntry := maps.Clone(c.once.called)
	c.branch++
	elseType := c.check(s.Else, 0)
	c.branch--
	c.once.called = onceEntry
	if c.vars.resolve(elseType) != TyNever {
		c.errAt(s.Else, cLetElseMustDiverge)
	}
	c.scope = saved
	c.held.patWhole = true
	c.letPattern = true
	c.checkPatternOn(s.Pattern, s.Init, got, s.Flags&syntax.FlagMut != 0, c.scope)
	c.letPattern = false
	c.taintPatternBindings(s.Pattern, c.restrictedAliasOf(s.Init))
	// When the pattern does not match, the whole initializer drops; the arm
	// that does match still drops whatever the pattern leaves unbound.
	if !c.info.Pats[s.Pattern].Borrow {
		c.dropTemporary(s.Init, c.scrutineeOf(got))
	}
	if c.irrefutable(s.Pattern, got) {
		c.errAt(s.Pattern, cLetElseIrrefutable)
	}
	pos, _ := c.patternFacts(s.Pattern, c.factPlace(s.Init))
	c.addFacts(pos)
	c.info.Matches[n] = MatchInfo{Exhaustive: false}
}

// cleanupStmt checks a defer / defer(fail) body as a Void statement with
// control flow forbidden inside.
