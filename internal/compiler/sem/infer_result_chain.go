package sem

import "kigumi/internal/compiler/syntax"

func (c *checker) isResultOperand(base TypeID) bool {
	if bn := c.r.Types.Node(base); bn.Kind == KRef {
		base = c.vars.resolve(bn.Elem)
	}
	_, _, ok := c.r.Types.IsResult(base)
	return ok
}

func (c *checker) resultChainOn(n, o syntax.NodeID) TypeID {
	try := c.t.OptMemberAsTry(o)
	if c.info.ResultTries == nil {
		c.info.ResultTries = map[syntax.NodeID]syntax.NodeID{}
	}
	c.info.ResultTries[o] = try
	body, spine, clones := c.rebaseChain(n, o, c.t.OptMemberAsMember(o, try))
	c.growTables()
	t := c.vars.resolve(c.synth(body))
	c.copyChainUses(spine, o, clones)
	if t == TyPoison {
		return TyPoison
	}
	if c.info.ResultChains == nil {
		c.info.ResultChains = map[syntax.NodeID]syntax.NodeID{}
	}
	c.info.ResultChains[n] = body
	return t
}

func (c *checker) failureExit(n syntax.NodeID) (syntax.NodeID, bool) {
	if c.t.Kind(n) == syntax.TryExpr {
		return n, true
	}
	try := c.info.ResultTries[n]
	return try, try != 0
}
