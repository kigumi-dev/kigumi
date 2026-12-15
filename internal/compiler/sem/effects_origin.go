package sem

import (
	"slices"

	"kigumi/internal/compiler/syntax"
)

// argRoot traces an argument or receiver expression to the storage it names:
// a parameter of the enclosing body, a fresh local, or an unknown origin.
func (c *checker) argRoot(a syntax.NodeID) int16 {
	a = c.t.Unparen(a)
	for c.t.Kind(a) == syntax.BorrowExpr {
		a = c.t.View(a).AsBorrow().Operand().ID()
	}
	p, ok := c.buildPlace(a)
	if !ok {
		return argRootUnknown
	}
	ent := c.r.Entities[p.Root]
	switch ent.Kind {
	case EntParam:
		if i := c.ownLambdaParam(p.Root); i >= 0 {
			if c.paramBackedByCaller(p.Root, a) {
				return argRootOwnBase - int16(i)
			}
			return argRootLocal
		}
		if ent.Parent != c.fn {
			return argRootUnknown
		}
		return c.paramRoot(p.Root, a)
	case EntLocal:
		// A reference local may point into caller storage; treating it as
		// fresh would let a pure body mutate the caller through it.
		if c.r.Types.Kind(ent.Type) == KRef {
			return argRootUnknown
		}
		return c.holderRoot(p.Root)
	}
	return argRootUnknown
}

// ownLambdaParam is the index of p among the innermost closure's parameters, or -1.
func (c *checker) ownLambdaParam(p EntityID) int {
	if len(c.lambdas) == 0 {
		return -1
	}
	if i := slices.Index(c.lambdas[len(c.lambdas)-1].params, p); i < 64 {
		return i
	}
	return -1
}

func (c *checker) paramRoot(p EntityID, a syntax.NodeID) int16 {
	if c.isMutSelf(p) || c.paramBackedByCaller(p, a) || c.paramLends(p) {
		return c.callerSlot(p)
	}
	return argRootLocal
}

func (c *checker) callerSlot(p EntityID) int16 {
	if c.isMutSelf(p) {
		return argRootSelf
	}
	if i := slices.Index(c.r.Fn(c.fn).Params, p); i >= 0 && i < 64 {
		return int16(i)
	}
	return argRootUnknown
}

func (c *checker) isMutSelf(p EntityID) bool {
	return p == c.r.Fn(c.fn).SelfParam && c.r.Entities[p].Flags&EfMut != 0
}

func (c *checker) paramLends(p EntityID) bool {
	t := c.r.Entities[p].Type
	return c.r.Types.RefMut(c.vars.resolve(t)) || c.holdsLentRef(t)
}

// holderRoot follows a local that carries a `&mut` to the caller storage it
// may lend: one parameter names it, two different ones cannot be told apart.
func (c *checker) holderRoot(local EntityID) int16 {
	if !c.holdsLentRef(c.r.Entities[local].Type) {
		return argRootLocal
	}
	roots, _ := c.exclusiveRoots(local, 0)
	found := argRootLocal
	for _, root := range roots {
		if root == local {
			continue
		}
		var r int16
		switch e := &c.r.Entities[root]; {
		case e.Kind == EntParam && c.ownLambdaParam(root) >= 0:
			if !c.paramLends(root) {
				continue
			}
			r = argRootOwnBase - int16(c.ownLambdaParam(root))
		case e.Kind == EntParam && e.Parent == c.fn && c.paramLends(root):
			r = c.callerSlot(root)
		case e.Kind == EntParam && e.Parent == c.fn:
			continue
		case e.Kind == EntLocal && c.r.Types.Kind(e.Type) == KRef && len(c.aliasSources(root, 0)) == 0:
			return argRootUnknown
		default:
			continue
		}
		switch {
		case r == argRootLocal || r == found:
		case found == argRootLocal:
			found = r
		default:
			return argRootUnknown
		}
	}
	return found
}

// paramBackedByCaller: a `&mut` parameter or a by-value one whose field path opens a mutable reference reaches
// caller storage; a plain `mut` by-value parameter is a local copy.
func (c *checker) paramBackedByCaller(p EntityID, n syntax.NodeID) bool {
	t := c.vars.resolve(c.r.Entities[p].Type)
	if c.r.Types.Kind(t) == KRef && c.r.Types.RefMut(t) {
		return true
	}
	if t := c.vars.resolve(c.info.Types[n]); c.r.Types.Kind(t) == KRef && c.r.Types.RefMut(t) {
		return true
	}
	for i := 0; n != 0 && i < 64; i++ {
		switch c.t.Kind(n) {
		case syntax.MemberExpr, syntax.BracketExpr:
			n = c.t.View(n).Base().ID()
			bt := c.vars.resolve(c.info.Types[n])
			if c.r.Types.Kind(bt) == KRef && c.r.Types.RefMut(bt) {
				return true
			}
		default:
			return false
		}
	}
	return false
}

// setCallOrigins records each argument's storage origin on the EdgeCall, so
// effect inference can tell a caller-visible mutation from a local one.
func (c *checker) setCallOrigins(from int, args []syntax.NodeID, recv syntax.NodeID) {
	edges := *c.edges
	if from < 0 || from >= len(edges) || edges[from].Kind != EdgeCall {
		return
	}
	edges[from].CallOrigins = c.originsOf(args, recv)
}

func (c *checker) originsOf(args []syntax.NodeID, recv syntax.NodeID) CallOrigins {
	var o CallOrigins
	if recv != 0 {
		o.RecvRoot, o.RecvKnown = c.argRoot(recv), true
		o.Generic |= c.placeBit(recv, 15, c.typeParamPlace)
		o.Lent |= c.placeBit(recv, 15, c.holdsLentRef)
	}
	if len(args) > len(o.ArgRoots) {
		return o
	}
	o.ArgCount = uint8(len(args))
	for i, a := range args {
		o.ArgRoots[i] = c.argRoot(a)
		o.Generic |= c.placeBit(a, uint(i), c.typeParamPlace)
		o.Lent |= c.placeBit(a, uint(i), c.holdsLentRef)
	}
	return o
}

func (c *checker) placeBit(a syntax.NodeID, bit uint, pred func(TypeID) bool) uint16 {
	a = c.t.Unparen(a)
	for c.t.Kind(a) == syntax.BorrowExpr {
		a = c.t.View(a).AsBorrow().Operand().ID()
	}
	t := c.vars.resolve(c.info.Types[a])
	if c.r.Types.RefMut(t) {
		t = c.vars.resolve(c.r.Types.Node(t).Elem)
	}
	if pred(t) {
		return 1 << bit
	}
	return 0
}

func (c *checker) typeParamPlace(t TypeID) bool { return c.r.Types.Kind(t) == KParam }
