package sem

import "kigumi/internal/compiler/syntax"

// ffiCastCheck gates `ffi.cast` and `ffi.castFnOpt`: raw pointers convert to raw pointers, and only `*const u8` / `*mut u8` convert to and from a C function pointer.
func (c *checker) ffiCastCheck(n syntax.NodeID, fn EntityID, inst []TypeID) {
	e := &c.r.Entities[fn]
	if c.r.Packages[e.Pkg].Path != "std/ffi" || c.r.Fn(fn).Owner != 0 {
		return
	}
	var from, to TypeID
	switch {
	case e.Name == "cast" && len(inst) == 2:
		to, from = c.vars.resolve(inst[0]), c.vars.resolve(inst[1])
	case e.Name == "castFnOpt" && len(inst) == 1:
		to, from = c.vars.resolve(inst[0]), c.r.Types.Ptr(TyU8, false)
	default:
		return
	}
	from, to = c.vars.defaulted(from), c.vars.defaulted(to)
	if c.castDeferred(from) || c.castDeferred(to) || c.castPair(from, to, e.Name == "castFnOpt") {
		return
	}
	c.errAt(n, cFFICast, e.Name, c.r.TypeString(from), c.r.TypeString(to))
}

// castDeferred is a type not known yet, or a type parameter inside std/ffi itself, where the generic wrapper is checked at its own callers.
func (c *checker) castDeferred(t TypeID) bool {
	k := c.r.Types.Kind(t)
	return t == TyPoison || t == 0 || k == KVar || k == KParam && c.r.Packages[c.pkg].Path == "std/ffi"
}

func (c *checker) castPair(from, to TypeID, optional bool) bool {
	tt := c.r.Types
	bytes := func(t TypeID) bool { return tt.Kind(t) == KPtr && tt.Node(t).Elem == TyU8 }
	switch {
	case optional:
		return tt.IsCFn(to)
	case tt.IsCFn(to):
		return bytes(from)
	case tt.IsCFn(from):
		return bytes(to)
	}
	return tt.Kind(from) == KPtr && tt.Kind(to) == KPtr
}
