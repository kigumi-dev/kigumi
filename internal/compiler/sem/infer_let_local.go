package sem

func (c *checker) markLetInfer(t TypeID) {
	t = c.vars.resolve(t)
	if t == 0 || !c.r.Types.ContainsVar(t) {
		return
	}
	n := c.r.Types.Node(t)
	if n.Kind == KRef {
		t = c.vars.resolve(n.Elem)
		if t == 0 || !c.r.Types.ContainsVar(t) {
			return
		}
		n = c.r.Types.Node(t)
	}
	if n.Kind != KNamed {
		return
	}
	c.markLetInferType(n.Elem)
	for _, a := range n.Args {
		c.markLetInferType(a)
	}
}

func (c *checker) markLetInferType(t TypeID) {
	t = c.vars.resolve(t)
	if t == 0 || !c.r.Types.ContainsVar(t) {
		return
	}
	n := c.r.Types.Node(t)
	if n.Kind == KVar {
		i := n.Var
		v := c.vars
		if v.binding[i] != 0 || v.keepOpen[i] || v.intLocal[i] || v.pending[i] != 0 ||
			len(v.lits[i]) != 0 || v.emptyArrays[i] || v.lifetimeDefault[i] != 0 {
			return
		}
		if _, ok := c.methodValues.deferrable[i]; ok {
			return
		}
		v.keepOpen[i] = true
		v.letOpen[i] = true
		return
	}
	c.markLetInferType(n.Elem)
	for _, a := range n.Args {
		c.markLetInferType(a)
	}
}
