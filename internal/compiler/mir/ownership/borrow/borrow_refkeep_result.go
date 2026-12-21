package borrow

import (
	"slices"

	"kigumi/internal/compiler/sem"
)

// fnResultShape is a function or closure's declared result type, return lifetime and declared parameters.
func (c *borrowCheck) fnResultShape(ent sem.EntityID) (ret sem.TypeID, retLt sem.EntityID, params []sem.EntityID, ok bool) {
	switch c.p.R.Entity(ent).Kind {
	case sem.EntFn:
		info := c.p.R.Fn(ent)
		return c.p.R.Types.Node(info.Sig).Elem, info.RetLifetime, c.declaredParams(ent), true
	case sem.EntClosure:
		info := c.p.R.Closure(ent)
		return info.Ret, 0, info.Params, true
	}
	return 0, 0, nil, false
}

// paramIsRef reports whether declared parameter q of ent is a reference or receiver lent by its caller.
func (c *borrowCheck) paramIsRef(ent sem.EntityID, q sem.EntityID) bool {
	if c.p.R.Entity(ent).Kind == sem.EntFn {
		info := c.p.R.Fn(ent)
		if q == info.SelfParam {
			return info.Recv == sem.RecvSelf || info.Recv == sem.RecvMut
		}
	}
	return c.p.R.Types.Kind(c.p.R.Entity(q).Type) == sem.KRef
}

// resultMayHoldType reports whether a value of t may carry a borrow: a named lifetime or type
// parameter it names, an opaque layout, or a Future, Task, closure or interface keeping one.
func (c *borrowCheck) resultMayHoldType(t sem.TypeID) bool {
	return c.mayHold(t) || c.holdsDeferred(t)
}

// resultNamesNewParam reports whether t names a non-lifetime type parameter that arg does not.
// A value built from a borrowed referent can only carry that borrow through such a parameter.
func (c *borrowCheck) resultNamesNewParam(t, arg sem.TypeID) bool {
	ret := c.valueTypeParams(t)
	if len(ret) == 0 {
		return false
	}
	have := c.valueTypeParams(arg)
	return slices.ContainsFunc(ret, func(p sem.EntityID) bool { return !slices.Contains(have, p) })
}

// valueTypeParams lists the non-lifetime type parameters of t.
func (c *borrowCheck) valueTypeParams(t sem.TypeID) []sem.EntityID {
	var out []sem.EntityID
	for _, p := range c.p.R.Types.Params(t) {
		if !c.p.R.TypeParam(p).IsLifetime {
			out = append(out, p)
		}
	}
	return out
}

// resultUsesOwnerParam reports whether t mentions a type parameter of the receiver's owner type.
func (c *borrowCheck) resultUsesOwnerParam(ent sem.EntityID, t sem.TypeID) bool {
	if c.p.R.Entities[ent].Kind != sem.EntFn {
		return false
	}
	info := c.p.R.Fn(ent)
	if info.Owner == 0 || info.RecvPattern != 0 {
		return false
	}
	count := len(info.RecvParams)
	if count == 0 {
		decl := c.p.R.TypeDecl(info.Owner)
		if decl == nil {
			return false
		}
		count = len(decl.Params)
	}
	if count == 0 || len(info.TypeParams) < count {
		return false
	}
	owner := info.TypeParams[:count]
	return slices.ContainsFunc(c.valueTypeParams(t), func(p sem.EntityID) bool { return slices.Contains(owner, p) })
}

// resultKeepsOwn reports whether a value of ent's result type may carry the borrow parameter slot j is.
// A named reference borrow may appear inside a type parameter's instantiation. An anonymous one leaves
// only when the result is deferred or names a type parameter the parameter's own type lacks; a result
// that names only the parameter's own type parameters keeps what its referent holds, not the borrow.
func (c *borrowCheck) resultKeepsOwn(ent sem.EntityID, j int) bool {
	ret, _, params, ok := c.fnResultShape(ent)
	if !ok || j < 0 || j >= len(params) {
		return true
	}
	q := params[j]
	if q == 0 || !c.paramIsRef(ent, q) {
		return true
	}
	if c.p.R.Local(q).Lifetime != 0 || c.holdsDeferred(ret) {
		return true
	}
	if c.resultUsesOwnerParam(ent, ret) {
		return true
	}
	return c.resultNamesNewParam(ret, c.p.R.Entity(q).Type)
}

// resultMayKeepHeld reports whether a value of ent's result type may carry a borrow held inside an
// argument's value or referent.
func (c *borrowCheck) resultMayKeepHeld(ent sem.EntityID) bool {
	ret, _, _, ok := c.fnResultShape(ent)
	return !ok || c.resultMayHoldType(ret)
}

// refResultKeepsAt reports whether callee ent's result of type dst may keep what arg lends in kind.
func (c *borrowCheck) refResultKeepsAt(ent sem.EntityID, j int, kind refKind, arg, dst sem.TypeID) bool {
	if ent == 0 {
		return true
	}
	if kind == refHeld {
		return c.resultMayHoldType(dst)
	}
	_, _, params, ok := c.fnResultShape(ent)
	if !ok || j < 0 || j >= len(params) {
		return true
	}
	q := params[j]
	if q == 0 || !c.paramIsRef(ent, q) {
		return true
	}
	if c.p.R.Local(q).Lifetime != 0 || c.holdsDeferred(dst) {
		return true
	}
	if c.resultUsesOwnerParam(ent, dst) {
		return true
	}
	if c.p.R.Types.Kind(dst) == sem.KRef || c.p.R.Types.CarriesBorrow(dst) || c.facts().HoldsBorrow(dst) {
		return true
	}
	return c.resultNamesNewParam(dst, arg)
}

// typeResultKeepsOwn is refResultKeepsAt for a function value type.
func (c *borrowCheck) typeResultKeepsOwn(ret, arg sem.TypeID) bool {
	tt := c.p.R.Types
	if tt.Kind(arg) != sem.KRef {
		return true
	}
	if tt.Node(arg).Lifetime != 0 || c.holdsDeferred(ret) {
		return true
	}
	if tt.Kind(ret) == sem.KRef || tt.CarriesBorrow(ret) {
		return true
	}
	return c.resultNamesNewParam(ret, arg)
}

// maskKeptResult drops result parameter bits an anonymous reference parameter cannot carry.
func (c *borrowCheck) maskKeptResult(ent sem.EntityID, res uint64) uint64 {
	ret, _, params, ok := c.fnResultShape(ent)
	if !ok {
		return res
	}
	if c.resultUsesOwnerParam(ent, ret) {
		return res
	}
	for j, q := range params {
		if j >= contentShift || q == 0 || !c.paramIsRef(ent, q) || c.p.R.Local(q).Lifetime != 0 {
			continue
		}
		if !c.holdsDeferred(ret) && !c.resultNamesNewParam(ret, c.p.R.Entity(q).Type) {
			res &^= 1 << j
		}
	}
	return res
}

// maskRefResult is maskKeptResult over a refs-run summary: own bits of anonymous reference parameters
// are dropped, and no bit survives when the result type can hold no borrow.
func (c *borrowCheck) maskRefResult(ent sem.EntityID, res uint64) uint64 {
	ret, _, params, ok := c.fnResultShape(ent)
	if !ok {
		return res
	}
	if !c.resultMayHoldType(ret) {
		return 0
	}
	if c.resultUsesOwnerParam(ent, ret) {
		return res
	}
	for j, q := range params {
		if j >= contentShift || q == 0 || !c.paramIsRef(ent, q) || c.p.R.Local(q).Lifetime != 0 {
			continue
		}
		if !c.holdsDeferred(ret) && !c.resultNamesNewParam(ret, c.p.R.Entity(q).Type) {
			res &^= 1 << j
		}
	}
	return res
}
