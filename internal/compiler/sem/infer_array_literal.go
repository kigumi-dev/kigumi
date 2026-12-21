package sem

import "kigumi/internal/compiler/syntax"

// arrayLiteral checks `[a, b, c]` as `of[T, N]` and `[v; N]` as `filled[T, N]`; an expected `[E; M]`
// fixes T = E, otherwise T comes from the items and an empty `[]` must get it before the statement ends.
func (c *checker) arrayLiteral(n, ctor syntax.NodeID, args []syntax.NodeID, want TypeID) TypeID {
	fixed := c.r.langItem(c.f, n, arrayTypeKey)
	if fixed == 0 {
		c.synthArgs(args)
		return TyPoison
	}
	want = c.vars.resolve(want)
	if tt := c.r.Types; tt.Kind(want) == KNamed && tt.Node(want).Ent == tt.arrayEnt && tt.arrayEnt != 0 {
		c.synthArgs(args)
		c.errAtHelp(n, "build an `Array` with `Array.of(a, b, c)`, or `Array.empty()` for none", cArrayLiteralNotArray, want)
		return TyPoison
	}
	var elem TypeID
	if c.r.isFixedArray(want) {
		elem = c.r.Types.Node(want).Args[0]
	} else {
		elem = c.vars.fresh(n, "T")
	}
	params := c.r.typeDecl(fixed).Params
	name, count := "of", TypeID(0)
	if lenNode := c.t.View(ctor).AsArrayCtor().Len(); lenNode.Valid() {
		name, count = "filled", c.r.resolveExprGenericArg(c.f, c.scope, lenNode.ID(), entAt(params, 1))
		c.r.checkArrayLen(c.f, lenNode.ID(), count)
	} else {
		count = c.r.Types.ConstVal(int64(len(args)), TyUsize)
		if i, ok := c.vars.index(elem); ok && len(args) == 0 {
			c.vars.markEmptyArray(i)
		}
	}
	set, ok := c.r.typeDecl(fixed).Members[name]
	if !ok || len(c.r.Overloads[set].Members) != 1 {
		c.r.langItemMissingAt(c.f, n, name)
		c.synthArgs(args)
		return TyPoison
	}
	if want != 0 {
		c.unifyWant(n, c.r.Types.Named(fixed, []TypeID{elem, count}), want)
	}
	return c.callFn(n, c.r.Overloads[set].Members[0], []TypeID{elem, count}, args, want, 0, 0)
}

// arrayTypeHead reads `[T; N]` before `.` as the array type when T names a type, as in
// `[T; N].len`; with a value in T it stays the repeat literal.
func (c *checker) arrayTypeHead(n syntax.NodeID) (headRef, bool) {
	elem, _, ok := arrayTypeParts(c.t, n)
	if !ok || !c.namesType(elem) {
		return headRef{}, false
	}
	ent, args, ok := c.r.exprAsArrayType(c.f, c.scope, n)
	if !ok {
		return headRef{kind: headNone}, true
	}
	return headRef{kind: headType, ent: ent, args: args}, true
}

// namesType reports, without diagnostics, whether an expression spells a type.
func (c *checker) namesType(n syntax.NodeID) bool {
	v := c.t.View(n)
	switch v.Kind() {
	case syntax.Ident:
		b, _, ok := c.r.lookup(c.scope, v.Tok().Text())
		if !ok || b.Ent == 0 {
			return false
		}
		switch e := &c.r.Entities[c.r.follow(b.Ent)]; e.Kind {
		case EntType, EntAlias:
			return true
		case EntTypeParam:
			return !c.r.typeParam(c.r.follow(b.Ent)).IsConst
		}
	case syntax.BracketExpr:
		return c.namesType(v.AsBracket().Base().ID())
	case syntax.TryExpr:
		return c.namesType(v.AsTry().Operand().ID())
	case syntax.Paren:
		return c.namesType(v.AsParen().Inner().ID())
	case syntax.CallExpr:
		elem, _, ok := arrayTypeParts(c.t, n)
		return ok && c.namesType(elem)
	}
	return false
}

// headTypeName spells a type head for a diagnostic: `[u8; 4]` in full, since the array type has no name.
func (c *checker) headTypeName(head headRef) string {
	if head.ent == c.r.langItems[arrayTypeKey] && len(head.args) == 2 {
		return c.r.TypeString(c.r.Types.Named(head.ent, head.args))
	}
	return c.r.entityName(head.ent)
}

// arrayLiteralAt is the source of the array literal at n: diagnostics name it, not the prelude call it lowers to.
func (r *Result) arrayLiteralAt(f FileID, n syntax.NodeID) (string, bool) {
	if f == 0 || n == 0 {
		return "", false
	}
	return syntax.ArrayLiteralText(r.tree(f), n)
}

// arrayInternal reports a std-internal associated function of `[T; N]` reached as `[u8; 4].filled(...)`, with
// the spelling user code has for it.
func (c *checker) arrayInternal(n syntax.NodeID, owner EntityID, members []EntityID) bool {
	if owner != c.r.langItems[arrayTypeKey] || len(members) != 1 {
		return false
	}
	e := &c.r.Entities[members[0]]
	if c.r.visibleFrom(e.Vis, c.pkg) {
		return false
	}
	c.errAtHelp(n, "build the array with `[value; N]` or `[a, b, c]`, or with the functions of std/array", cNotVisible, e.Name, c.r.visText(e.Vis), c.r.Packages[e.Pkg].Path)
	return true
}

// spacedIndexHelp reads `a [0]`, a whitespace call with an array literal, as an index written with a space.
func (c *checker) spacedIndexHelp(n, callee syntax.NodeID, args []syntax.NodeID) string {
	if c.t.Kind(n) != syntax.WsCallExpr || len(args) != 1 {
		return ""
	}
	lit, ok := syntax.ArrayLiteralText(c.t, args[0])
	if !ok {
		return ""
	}
	return "an index takes no space: did you mean `" + c.r.exprName(c.f, callee) + lit + "`?"
}
