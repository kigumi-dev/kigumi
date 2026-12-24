package sem

import (
	"cmp"

	"kigumi/internal/compiler/syntax"
)

// settle runs at a statement boundary: unbound variables become their literal default or an infer-unresolved error,
// and pending literal nodes are range-checked against the final type.
func (v *varStore) settle(c *checker) {
	for i := v.first; i < len(v.binding); i++ {
		if v.binding[i] != 0 || v.keepOpen[i] {
			continue
		}
		switch {
		case v.pending[i] == 1:
			v.setBinding(uint32(i), TyI64)
		case v.pending[i] == 2:
			v.setBinding(uint32(i), TyF64)
		case v.lifetimeDefault[i] != 0:
			v.setBinding(uint32(i), v.lifetimeDefault[i])
		case v.emptyArrays[uint32(i)]:
			c.errAt(v.origin[i], cArrayEmptyNoTyp)
			v.setBinding(uint32(i), TyPoison)
		case c.deferInference(uint32(i)):
		default:
			c.reportUnresolvedVar(uint32(i))
			v.setBinding(uint32(i), TyPoison)
		}
	}
	for i := v.first; i < len(v.binding); i++ {
		if v.keepOpen[i] {
			continue
		}
		final := v.resolve(v.binding[i])
		if v.containsOpenKeep(final) {
			continue
		}
		for _, lit := range v.lits[i] {
			if c.checkLiteralFits(lit, final) {
				c.adoptTails(lit, final)
				c.setType(lit, final)
			}
		}
	}
}

func (c *checker) reportUnresolvedVar(i uint32) {
	v := c.vars
	hint := "explicit type arguments or an annotation"
	if note, ok := v.notes[i]; ok {
		hint = note
	}
	c.errAt(v.origin[i], cInferUnresolved, v.names[i], hint)
}

// settleLiterals binds the pending literal variables inside t to their
// defaults now, for positions that need a concrete type early.
func (v *varStore) settleLiterals(t TypeID) TypeID {
	t = v.resolve(t)
	if t == 0 || !v.r.Types.ContainsVar(t) {
		return t
	}
	n := v.r.Types.Node(t)
	if n.Kind == KVar {
		if v.keepOpen[n.Var] {
			return t
		}
		switch v.pending[n.Var] {
		case 1:
			v.bind(n.Var, TyI64)
		case 2:
			v.bind(n.Var, TyF64)
		}
		return v.resolve(t)
	}
	for _, a := range n.Args {
		v.settleLiterals(a)
	}
	v.settleLiterals(n.Elem)
	return v.resolve(t)
}

// defaulted resolves t for display, replacing pending literal variables
// with the type they would settle to.
func (v *varStore) defaulted(t TypeID) TypeID {
	t = v.resolve(t)
	if t == 0 || !v.r.Types.ContainsVar(t) {
		return t
	}
	tt := v.r.Types
	n := tt.Node(t)
	if n.Kind == KVar {
		switch v.pending[n.Var] {
		case 1:
			return TyI64
		case 2:
			return TyF64
		}
		return cmp.Or(v.lifetimeLabel[n.Var], t)
	}
	args := make([]TypeID, len(n.Args))
	for i, a := range n.Args {
		args[i] = v.defaulted(a)
	}
	return tt.Intern(typeNode{Kind: n.Kind, Flags: n.Flags, Ent: n.Ent, Elem: v.defaulted(n.Elem), Lifetime: v.defaulted(n.Lifetime), Var: n.Var, Args: args})
}

func (v *varStore) notePending(i uint32, lit syntax.NodeID) {
	v.lits[i] = append(v.lits[i], lit)
}

// literalLabel resolves t for a mismatch diagnostic (E400): unlike defaulted, a bare
// unsettled pending variable keeps its untyped literal type so the two sides don't render under the same name.
func (v *varStore) literalLabel(t TypeID) TypeID {
	if i, ok := v.index(v.resolve(t)); ok {
		if v.intLocal[i] && v.pending[i] == 1 {
			return TyI64
		}
		switch v.pending[i] {
		case 1:
			return TyUntypedInt
		case 2:
			return TyUntypedFloat
		}
	}
	return v.defaulted(t)
}

// settleIntLocals binds unresolved integer-local variables at a boundary and range-checks their literals.
func (c *checker) settleIntLocals(minDepth int) {
	v := c.vars
	for i := 0; i < len(v.binding); i++ {
		if !v.intLocal[i] || v.intDepth[i] < minDepth || v.intDone[i] {
			continue
		}
		if v.binding[i] == 0 {
			v.setBinding(uint32(i), TyI64)
		}
	}
	checked := map[syntax.NodeID]bool{}
	for i := 0; i < len(v.binding); i++ {
		if !v.intLocal[i] || v.intDepth[i] < minDepth || v.intDone[i] {
			continue
		}
		v.intDone[i] = true
		final := v.resolve(v.r.Types.Var(uint32(i)))
		if init := v.localInit[i]; init != 0 && !checked[init] {
			checked[init] = true
			c.finishIntLiteral(init, final)
		}
		for _, lit := range v.lits[i] {
			if checked[lit] {
				continue
			}
			checked[lit] = true
			c.finishIntLiteral(lit, final)
		}
	}
}

func (c *checker) finishIntLiteral(node syntax.NodeID, final TypeID) {
	switch c.t.Kind(node) {
	case syntax.Paren:
		inner := c.t.View(node).AsParen().Inner().ID()
		c.finishIntLiteral(inner, final)
		c.setType(node, c.vars.resolve(c.info.Types[inner]))
		return
	case syntax.BorrowExpr:
		b := c.t.View(node).AsBorrow()
		c.finishIntLiteral(b.Operand().ID(), final)
		c.setType(node, c.r.Types.Ref(final, b.Flags()&syntax.FlagMut != 0))
		return
	}
	lit := c.literalNode(node)
	if !c.checkLiteralFits(lit, final) {
		return
	}
	c.adoptTails(node, final)
	c.setType(node, final)
}
