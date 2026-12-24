package sem

import "kigumi/internal/compiler/syntax"

func (c *checker) settlePendingReceiver(recv, valueType TypeID, name string, args []syntax.NodeID) (TypeID, TypeID) {
	i, ok := c.vars.pendingIndex(valueType)
	if !ok {
		return recv, valueType
	}
	untyped := TyUntypedInt
	if c.vars.pending[i] == 2 {
		untyped = TyUntypedFloat
	}
	resolved, ok := c.resolveLiteralReceiver(untyped, name)
	if hinted, hok := c.selfArgReceiver(untyped, name, args); hok {
		resolved, ok = hinted, true
	}
	if ok && c.vars.unify(valueType, resolved) {
		return c.vars.resolve(recv), c.vars.resolve(valueType)
	}
	return recv, valueType
}
