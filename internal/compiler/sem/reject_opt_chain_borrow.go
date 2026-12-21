package sem

import "kigumi/internal/compiler/syntax"

// rejectBorrowedChainLeaf: a chain over an Option whose payload carries a borrow reads its non-Copy field leaf
// through that borrow, so like `r.f` it would copy what the referent owns.
func (c *checker) rejectBorrowedChainLeaf(n, body syntax.NodeID, t TypeID) bool {
	leaf := c.t.Unparen(body)
	if c.t.Kind(leaf) != syntax.MemberExpr || !c.readsThroughBorrow(leaf) {
		return false
	}
	return c.rejectBorrowedField(n, leaf, t)
}

// rejectBorrowedOptField is rejectBorrowedChainLeaf for a single `o?.f` over a payload typed `&T`.
func (c *checker) rejectBorrowedOptField(n syntax.NodeID, elem, t TypeID) bool {
	return c.r.Types.Kind(elem) == KRef && c.rejectBorrowedField(n, n, t)
}

func (c *checker) rejectBorrowedField(n, field syntax.NodeID, t TypeID) bool {
	if c.isCopyType(t) || c.r.Types.CarriesBorrow(t) {
		return false
	}
	if ent := c.info.Uses[field]; ent == 0 || c.r.Entities[ent].Kind != EntField {
		return false
	}
	name := c.takeName(n)
	c.errAtHelp(n, "match on the option and borrow the field with `&`, or clone it", cFieldValueMove, name, t, name, name)
	return true
}

// readsThroughBorrow reports whether a member chain reaches its field through a value typed `&T`.
func (c *checker) readsThroughBorrow(n syntax.NodeID) bool {
	for cur := c.t.Unparen(c.t.View(n).AsMember().Base().ID()); ; {
		if c.r.Types.Kind(c.vars.resolve(c.info.Types[cur])) == KRef {
			return true
		}
		if c.t.Kind(cur) != syntax.MemberExpr {
			return false
		}
		cur = c.t.Unparen(c.t.View(cur).AsMember().Base().ID())
	}
}
