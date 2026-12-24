package sem

import (
	"math/big"

	"kigumi/internal/compiler/syntax"
)

// ConstArgKind says how a caller produces one hidden const-parameter
// argument.
type ConstArgKind uint8

const (
	ConstArgLit ConstArgKind = iota
	ConstArgLocal
)

// ConstArg is one hidden const-parameter argument a call passes after its
// witness arguments, mirroring WitnessArg's role for interface witnesses.
type ConstArg struct {
	Kind  ConstArgKind
	Value *big.Int
	Type  TypeID
	Local EntityID
}

// Valid reports whether a resolved argument can be lowered; the zero ConstArg
// is ConstArgLit with no value.
func (a ConstArg) Valid() bool {
	return a.Value != nil || a.Kind == ConstArgLocal && a.Local != 0
}

// Literal is the value a literal argument is passed as: a Bool parameter as a Bool, any other as an Int.
func (a ConstArg) Literal() Literal {
	if a.Type == TyBool {
		return Literal{Kind: LitBool, Bool: a.Value.Sign() != 0}
	}
	return Literal{Kind: LitInt, Int: new(big.Int).Set(a.Value)}
}

// constParamsOf must enumerate params in the same order declareConstParams
// binds their hidden locals, since calls match ConstArgs positionally.
func (r *Result) constParamsOf(id EntityID) []EntityID {
	info := r.Fn(id)
	var out []EntityID
	seen := map[EntityID]bool{}
	for _, p := range append(append([]EntityID{}, info.TypeParams...), info.RecvParams...) {
		if seen[p] || !r.typeParam(p).IsConst {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out
}

// ownerConstParamsOf lists the const params fixed by the receiver type; a
// witness bind captures exactly these and leaves method-own const params to
// the call.
func (r *Result) ownerConstParamsOf(id EntityID) []EntityID {
	var out []EntityID
	for _, p := range r.ownerParams(id) {
		if r.typeParam(p).IsConst {
			out = append(out, p)
		}
	}
	return out
}

// constParamLocalName stays unique per method even when it reuses its
// owner's type-param entity unchanged, since two methods never share a
// declScope.
func constParamLocalName(r *Result, param EntityID) string {
	if r.typeParam(param).Opened {
		return "$const:" + r.Entities[param].Name + "#" + itoa(int(r.Entities[param].Node))
	}
	return "$const:" + r.Entities[param].Name
}

// declareConstParams stores each const parameter as a hidden local so a
// closure captures it like any other local.
func (r *Result) declareConstParams(id EntityID) {
	info := r.Fn(id)
	scope := r.declScope(id)
	for _, p := range r.constParamsOf(id) {
		pinfo := r.typeParam(p)
		local := r.newEntity(Entity{Kind: EntLocal, Name: r.Entities[p].Name, Pkg: r.Entities[id].Pkg, File: r.Entities[id].File, Node: r.Entities[p].Node, Parent: id, Type: pinfo.ConstType})
		r.Entities[local].Detail = r.addLocal(LocalInfo{Scope: scope})
		r.define(scope, constParamLocalName(r, p), Binding{Ent: local})
		info.ConstParams = append(info.ConstParams, local)
	}
}

// constParamLocal mirrors witnessLocal for interface witnesses.
func (c *checker) constParamLocal(n syntax.NodeID, param EntityID) EntityID {
	b, found, ok := c.r.lookup(c.scope, constParamLocalName(c.r, param))
	if !ok || b.Ent == 0 {
		return 0
	}
	c.noteCapture(n, b.Ent, found)
	return b.Ent
}

// constArgFromType builds the ConstArg for a resolved instantiation
// argument; n and scope locate the call site
// so a forwarded const parameter is captured like a witness argument.
func (c *checker) constArgFromType(n syntax.NodeID, t TypeID) ConstArg {
	tt := c.r.Types
	switch tt.Kind(t) {
	case KConst:
		v, ty := tt.ConstValueBig(t)
		return ConstArg{Kind: ConstArgLit, Value: v, Type: ty}
	case KParam:
		if info := c.r.typeParam(tt.Node(t).Ent); info != nil && info.IsConst {
			return ConstArg{Kind: ConstArgLocal, Local: c.constParamLocal(n, tt.Node(t).Ent), Type: info.ConstType}
		}
	}
	return ConstArg{}
}

// allowedConstType reports whether t is a legal const parameter type:
// usize, a fixed-width integer (i128 and u128 included), Int or Bool.
func (r *Result) allowedConstType(t TypeID) bool {
	tt := r.Types
	return t == TyBool || tt.IsInteger(t)
}
