package sem

import "kigumi/internal/compiler/syntax"

// keepUnreadOnWrite returns a func that undoes the EfUsed mark a plain `x = v` puts on a binding nothing has read yet.
func (c *checker) keepUnreadOnWrite(lhs syntax.NodeID) func() {
	if c.t.Kind(lhs) != syntax.Ident {
		return func() {}
	}
	b, _, ok := c.r.lookup(c.scope, c.t.View(lhs).Tok().Text())
	if !ok || b.Ent == 0 {
		return func() {}
	}
	id := c.r.follow(b.Ent)
	if c.r.Entities[id].Kind != EntLocal || c.r.Entities[id].Flags&EfUsed != 0 {
		return func() {}
	}
	return func() { c.r.Entities[id].Flags &^= EfUsed }
}
