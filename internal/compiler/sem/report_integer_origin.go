package sem

import "kigumi/internal/compiler/syntax"

func (c *checker) noteIntegerOrigin(n syntax.NodeID, id EntityID, s letSlots, typ TypeID) {
	init := c.t.Unparen(s.Init)
	if s.Type != 0 || (typ != TyI64 && !c.vars.openIntLocal(typ)) || !isNumericLiteral(c.t, init) {
		return
	}
	value, ok := c.info.Literals[init]
	if !ok || value.Kind != constInt || value.Int.Sign() < 0 {
		return
	}
	if c.integerOrigins == nil {
		c.integerOrigins = map[EntityID]syntax.NodeID{}
	}
	c.integerOrigins[id] = n
}

func (c *checker) errMixedIntegers(n, rhs syntax.NodeID, left, right TypeID) {
	operand := rhs
	if left == TyI64 && right == TyUsize {
		switch c.t.Kind(n) {
		case syntax.Binary:
			operand = c.t.View(n).AsBinary().Left().ID()
		case syntax.AssignStmt:
			operand = c.t.View(n).AsAssign().Target().ID()
		}
	}
	if help := mixedUsizeHelp(left, right); help != "" {
		c.errIntegerOrigin(n, operand, help, cNumericMixed, left, right)
	} else {
		c.errAt(n, cNumericMixed, left, right)
	}
}

func (c *checker) errIntegerOrigin(n, operand syntax.NodeID, fallback string, code Code, args ...any) {
	d, ok := c.r.diagAt(c.f, n, code, args...)
	if !ok {
		return
	}
	if fallback != "" {
		d.Help = []string{fallback}
	}
	operand = c.t.Unparen(operand)
	id := c.info.Uses[operand]
	if decl := c.integerOrigins[id]; decl != 0 && c.t.Kind(operand) == syntax.Ident {
		s := letStmt(c.t, decl)
		e := c.r.Entity(id)
		value := c.info.Literals[c.t.Unparen(s.Init)]
		prefix := "let "
		if e.Flags&EfMut != 0 {
			prefix += "mut "
		}
		example := prefix + e.Name + ": usize = " + value.Int.String()
		inferred := c.r.TypeString(c.vars.resolve(e.Type))
		d = c.r.noteDecl(d, Binding{Ent: id}, "`"+e.Name+"` was inferred as `"+inferred+"` from this unannotated integer literal")
		d.Help = []string{"if `" + e.Name + "` holds lengths or indexes, annotate its declaration: `" + example + "`"}
		if e.Flags&EfMut != 0 && fallback != "" {
			d.Help = append(d.Help, "if assigned values may be negative, keep `Int` and "+fallback)
		}
	}
	c.r.emitDiag(c.f, d)
}
