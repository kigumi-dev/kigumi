package sem

import "kigumi/internal/compiler/syntax"

// checkPatternOn also sees the scrutinee expression: a `&T` scrutinee or a
// place read through a borrow is matched as T and its non-Copy bindings
// become `&U`.
func (c *checker) checkPatternOn(p, expr syntax.NodeID, scrutinee TypeID, mut bool, scope ScopeID) PatInfo {
	seen := map[string]syntax.NodeID{}
	whole := c.held.patWhole
	c.held.patWhole = false
	saved, savedMut := c.patBorrow, c.patBorrowMut
	c.patBorrow, c.patBorrowMut = expr != 0 && c.borrowedLeaf(expr), false
	scrutinee = c.vars.resolve(scrutinee)
	if n := c.r.Types.Node(scrutinee); n.Kind == KRef {
		c.patBorrow = true
		c.patBorrowMut = n.Flags&flagMut != 0
		if expr != 0 && c.r.Types.Kind(c.vars.resolve(n.Elem)) == KRef && c.t.Kind(p) != syntax.PatWildcard {
			c.errAtHelp(p, "the value is already a reference; match it without the outer `&`", cPatternKind, scrutinee)
			n.Elem = TyPoison
		}
		scrutinee = c.vars.resolve(n.Elem)
	}
	bound := len(c.locals)
	savedMoved := c.patMoved
	c.patMoved = patMoveLog{}
	info := c.patternInner(p, scrutinee, mut, seen)
	if !c.rejectDropDestructure(p, expr) && expr != 0 && !c.patBorrow {
		c.rejectScrutineeTake(expr, c.locals[bound:])
	}
	if expr != 0 {
		if whole && !c.patBorrow {
			c.reserveWhole(p, expr)
		} else {
			c.reservePatternMoves(expr, c.patMoved.moved)
		}
	}
	c.patMoved = savedMoved
	if c.patBorrowMut {
		c.noteCopyScrutinee(expr, c.locals[bound:])
	}
	if expr != 0 && c.patBorrowMut {
		c.noteLentBindings(p, expr, info, c.locals[bound:])
	} else if expr != 0 {
		c.noteDestructureLent(p, expr)
		c.inheritPatternCopy(expr, c.locals[bound:])
	}
	if expr != 0 && !mut {
		c.trackPatternPlaces(p, c.r.fnChainEnt(c.f, expr))
	}
	info.Borrow = c.patBorrow
	info.Mut = c.patBorrowMut
	c.patBorrow, c.patBorrowMut = saved, savedMut
	c.info.Pats[p] = info
	return info
}

// A mut borrow always binds `&mut T`, Copy or not: writing through it
// (`for x in &mut xs`) must reach the source, which a by-value Copy
// binding would not.
func (c *checker) bindingType(t TypeID) TypeID {
	if c.patBorrow && (c.patBorrowMut || !c.isCopyType(t)) {
		return c.r.Types.Ref(t, c.patBorrowMut)
	}
	return t
}

func (c *checker) scrutineeOf(t TypeID) TypeID {
	if n := c.r.Types.Node(c.vars.resolve(t)); n.Kind == KRef {
		return c.vars.resolve(n.Elem)
	}
	return t
}
