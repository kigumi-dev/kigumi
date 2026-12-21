package sem

import (
	"math/big"

	"kigumi/internal/compiler/syntax"
)

// instantiateRequirement gives a requirement's own type parameters fresh variables at each call, or the explicit ones.
func (c *checker) instantiateRequirement(n syntax.NodeID, req EntityID, sig TypeID, typeArgs []TypeID) (TypeID, map[EntityID]TypeID, []TypeID) {
	own := c.r.Fn(req).TypeParams
	if len(typeArgs) > len(own) {
		c.errAt(n, cTypeArgCount, c.r.Entities[req].Name, len(own), plural(len(own)), len(typeArgs))
		typeArgs = nil
	}
	if len(own) == 0 {
		return sig, nil, nil
	}
	subst := map[EntityID]TypeID{}
	inst := make([]TypeID, len(own))
	for i, p := range own {
		info := c.r.typeParam(p)
		switch {
		case i < len(typeArgs):
			t := typeArgs[i]
			if info.IsConst && !c.r.isConstArg(t) {
				if t != TyPoison {
					c.errAt(n, cConstArgKind, c.r.Entities[p].Name, "a const", "a type")
				}
				t = TyPoison
			} else if !info.IsConst && !info.IsLifetime && c.r.isConstArg(t) {
				if t != TyPoison {
					c.errAt(n, cConstArgKind, c.r.Entities[p].Name, "a type", "a const")
				}
				t = TyPoison
			}
			inst[i] = t
		case info.IsLifetime:
			inst[i] = c.freshLifetime(n, p)
		default:
			inst[i] = c.vars.fresh(n, c.r.Entities[p].Name)
		}
		subst[p] = inst[i]
	}
	c.deferConstraints(n, own, inst, subst)
	c.hintFnParams(own, inst, subst)
	c.noteInstSite(n, req, len(own), subst)
	return c.r.Types.Subst(sig, subst), subst, inst
}

// requirementConstArgs materializes the hidden const args a requirement call
// passes to its witness. They are the requirement's own const params, resolved
// by checkArgs from the call's arguments; a witness bind cannot fix them
// because they belong to each call.
func (c *checker) requirementConstArgs(n syntax.NodeID, req EntityID, subst map[EntityID]TypeID) []ConstArg {
	var out []ConstArg
	for _, p := range c.r.constParamsOf(req) {
		a := c.constArgFromType(n, c.vars.resolve(subst[p]))
		if !a.Valid() {
			a = ConstArg{Kind: ConstArgLit, Value: new(big.Int), Type: c.r.typeParam(p).ConstType}
		}
		out = append(out, a)
	}
	return out
}

func (c *checker) requirementFor(t TypeID, name string) EntityID {
	node := c.r.Types.Node(t)
	switch node.Kind {
	case KParam:
		for _, con := range c.r.typeParam(node.Ent).Constraints {
			if con.Kind == CIface {
				if req := c.r.requirement(c.r.Types.Node(con.Type).Ent, name); req != 0 {
					return req
				}
			}
		}
	case KIface:
		return c.r.requirement(node.Ent, name)
	}
	return 0
}

func (c *checker) hasRequirement(t TypeID, name string) bool {
	return c.requirementFor(t, name) != 0
}

func (r *Result) isConstArg(t TypeID) bool {
	switch r.Types.Kind(t) {
	case KConst:
		return true
	case KParam:
		return r.typeParam(r.Types.Node(t).Ent).IsConst
	}
	return false
}
