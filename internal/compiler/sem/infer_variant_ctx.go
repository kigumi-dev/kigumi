package sem

import "kigumi/internal/compiler/syntax"

// variantByType picks the variant of the ADT t from vs, or 0 when t names
// none or more than one of them.
func (c *checker) variantByType(vs []EntityID, t TypeID) EntityID {
	t = c.vars.resolve(t)
	n := c.r.Types.Node(t)
	if n.Kind != KNamed || c.r.Entities[n.Ent].Kind != EntType {
		return 0
	}
	var found EntityID
	for _, v := range vs {
		e := &c.r.Entities[v]
		if e.Kind != EntVariant || e.Parent != n.Ent {
			continue
		}
		if found != 0 {
			return 0
		}
		found = v
	}
	return found
}

// wantVariant resolves a bare constructor name shared by two same-package ADTs
// to the one whose ADT the expected type names.
func (c *checker) wantVariant(n syntax.NodeID, want TypeID) EntityID {
	if want == 0 || c.t.Kind(n) != syntax.Ident {
		return 0
	}
	name := c.t.View(n).Tok().Text()
	if name == "_" {
		return 0
	}
	if _, _, ok := c.r.lookup(c.scope, name); ok {
		return 0
	}
	vs := c.r.variantNames[c.pkg][name]
	if len(vs) < 2 {
		return 0
	}
	return c.variantByType(vs, want)
}
