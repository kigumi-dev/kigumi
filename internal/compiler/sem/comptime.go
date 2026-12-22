package sem

import (
	"slices"

	"kigumi/internal/compiler/syntax"
)

// ComptimeSite is a `comptime { ... }` block.
type ComptimeSite struct {
	File FileID
	Node syntax.NodeID
	Fn   EntityID
	// Consts are the const generic parameters of Fn the block reads, in the
	// order it first reads them: their values are compile-time arguments of
	// the block's own function, one per instantiation.
	Consts []EntityID
}

func (c *checker) synthComptimeBlock(n, inner syntax.NodeID) TypeID {
	saved, savedCtx := c.comptimeAt, c.comptimeCtx
	c.comptimeAt, c.comptimeCtx = len(c.lambdas)+1, len(c.ctxStack)
	t := c.synth(inner)
	c.comptimeAt, c.comptimeCtx = saved, savedCtx
	if !c.literalType(t) && !c.initRecordType(t, 0) {
		c.errAt(n, cComptimeResultType, c.r.TypeString(c.vars.settleLiterals(t)))
	}
	block := c.t.Span(inner)
	// A block in a lambda is lowered as part of the closure, which captures
	// the const parameter as an ordinary runtime local again.
	inLambda := len(c.lambdas) > 0
	var consts []EntityID
	c.walkNodes(inner, func(id syntax.NodeID) {
		ent := c.info.Uses[id]
		if ent == 0 {
			return
		}
		e := &c.r.Entities[ent]
		if e.Kind != EntLocal && e.Kind != EntParam {
			return
		}
		if def := c.t.Span(e.Node); e.File != c.f || def.Start < block.Start || def.End > block.End {
			// A const generic parameter is a compile-time constant, so its
			// value travels into the block's function as an argument.
			if !inLambda {
				if p, ok := c.r.comptimeConstParam(c.fn, ent); ok {
					if !slices.Contains(consts, p) {
						consts = append(consts, p)
					}
					return
				}
			}
			c.errAt(id, cComptimeRuntimeLocal, e.Name)
		}
	})
	c.r.Comptime = append(c.r.Comptime, ComptimeSite{File: c.f, Node: n, Fn: c.fn, Consts: consts})
	return t
}

// comptimeConstParam reports the const generic parameter fn's hidden local l
// carries. Only a block in fn's own body may read it: a closure's copy is a
// captured runtime local again.
func (r *Result) comptimeConstParam(fn, l EntityID) (EntityID, bool) {
	if fn == 0 || l == 0 {
		return 0, false
	}
	if e := r.Entities[l]; e.Kind != EntLocal || e.Parent != fn {
		return 0, false
	}
	params := r.constParamsOf(fn)
	locals := r.Fn(fn).ConstParams
	for i, local := range locals {
		if local == l && i < len(params) {
			return params[i], true
		}
	}
	return 0, false
}

// ConstParamLocal is the hidden local fn declares to carry param's value.
func (r *Result) ConstParamLocal(fn, param EntityID) (EntityID, bool) {
	params := r.constParamsOf(fn)
	locals := r.Fn(fn).ConstParams
	for i, p := range params {
		if p == param && i < len(locals) {
			return locals[i], true
		}
	}
	return 0, false
}

// HasConstComptime reports whether fn's own body holds a comptime block that
// reads a const generic parameter, so each instantiation must fold its own.
func (r *Result) HasConstComptime(fn EntityID) bool {
	if r.constComptime == nil {
		r.constComptime = map[EntityID]bool{}
	}
	if v, ok := r.constComptime[fn]; ok {
		return v
	}
	v := false
	for _, site := range r.Comptime {
		if site.Fn == fn && len(site.Consts) > 0 {
			v = true
			break
		}
	}
	r.constComptime[fn] = v
	return v
}

// leavesComptime reports whether a `?` or `await` at the current point would act on the comptime block itself.
func (c *checker) leavesComptime(n syntax.NodeID, what string) bool {
	if c.comptimeAt == 0 || len(c.lambdas) != c.comptimeAt-1 {
		return false
	}
	c.errAt(n, cComptimeFlow, what)
	return true
}

// comptimeKeyUnbound reports a key a comptime block reads that no `context` inside the block supplies.
func (c *checker) comptimeKeyUnbound(n syntax.NodeID, key EntityID) bool {
	if c.comptimeAt == 0 {
		return false
	}
	if _, _, ok := ctxStackFind(c.ctxStack[c.comptimeCtx:], key); ok {
		return false
	}
	c.errAt(n, cCtxForeignEntry, ctxComptimeWhat, key, ctxComptimeWhere)
	return true
}

// literalType is what a comptime block may produce: what a literal can spell.
func (c *checker) literalType(t TypeID) bool {
	switch {
	case t == TyBool, t == TyChar, t == TyString, t == TyBytes, t == TyUntypedInt, t == TyUntypedFloat, t == TyPoison:
		return true
	case c.vars.openIntLocal(t):
		return true
	}
	return c.r.Types.IsNumeric(t)
}

func (c *checker) walkNodes(n syntax.NodeID, f func(syntax.NodeID)) {
	f(n)
	for ch := range c.t.View(n).Children() {
		c.walkNodes(ch.ID(), f)
	}
}

// SetLiteral records the evaluated value of a comptime block.
func (r *Result) SetLiteral(f FileID, n syntax.NodeID, v Literal) {
	r.Files[f].Literals[n] = literalValue(v)
}

func literalValue(v Literal) constValue {
	cv := constValue{Int: v.Int, Float: v.Float, Str: v.Str, Bool: v.Bool, Char: v.Char}
	switch v.Kind {
	case LitInt:
		cv.Kind = constInt
	case LitFloat:
		cv.Kind = constFloat
	case LitString:
		cv.Kind = constString
	case LitBytes:
		cv.Kind = constBytes
	case LitBool:
		cv.Kind = constBool
	case LitChar:
		cv.Kind = constChar
	case LitRecord:
		cv.Kind = constRecord
		for _, f := range v.Fields {
			cv.Fields = append(cv.Fields, literalValue(f))
		}
	}
	return cv
}

// Only a const or static initializer may produce a record.
func (c *checker) initRecordType(t TypeID, depth int) bool {
	if c.fn == 0 || c.r.Fn(c.fn).InitOf == 0 || depth > 8 {
		return false
	}
	n := c.r.Types.Node(t)
	if n.Kind != KNamed || len(n.Args) > 0 {
		return false
	}
	info := c.r.typeDecl(n.Ent)
	if info.Form != FormRecord || len(info.Params) > 0 || len(info.Fields) == 0 {
		return false
	}
	for _, f := range info.Fields {
		ft := c.r.Entities[f].Type
		if !c.literalType(ft) && !c.initRecordType(ft, depth+1) {
			return false
		}
	}
	return true
}
