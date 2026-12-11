package sem

import (
	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/token"
)

// callShaped reports an operand whose type an overloaded call inside it can take from the expected float type.
func (c *checker) callShaped(n syntax.NodeID) bool {
	n = c.t.Unparen(n)
	switch c.t.Kind(n) {
	case syntax.CallExpr, syntax.WsCallExpr:
		return true
	case syntax.Binary:
		b := c.t.View(n).AsBinary()
		return c.callShaped(b.Left().ID()) || c.callShaped(b.Right().ID())
	case syntax.Unary:
		return c.callShaped(c.t.View(n).AsUnary().Operand().ID())
	}
	return false
}

// withFloat types operand n under the float type ctx when it holds a call, and plainly otherwise.
func (c *checker) withFloat(n syntax.NodeID, ctx TypeID) TypeID {
	if ctx == 0 || c.info.Types[n] != 0 || !c.callShaped(n) {
		return c.readThrough(c.vars.resolve(c.synthRead(n)))
	}
	return c.readThrough(c.vars.resolve(c.setType(n, c.synthKind(n, ctx))))
}

// floatOperands gives arithmetic operands the expected float type; without one, a call operand takes the float type
// of its sibling (the non-call operand first, else the left one), so `x32 < math.sin(1.0)` types the call as f32.
func (c *checker) floatOperands(op token.Kind, lhs, rhs syntax.NodeID, want TypeID) (l, r TypeID, ok bool) {
	tt := c.r.Types
	switch op {
	case token.Plus, token.Minus, token.Star, token.Slash, token.Percent:
		if w := c.vars.resolve(want); tt.IsFloat(w) && (c.callShaped(lhs) || c.callShaped(rhs)) {
			return c.withFloat(lhs, w), c.withFloat(rhs, w), true
		}
	case token.EqEq, token.NotEq, token.Lt, token.LtEq, token.Gt, token.GtEq:
	default:
		return 0, 0, false
	}
	if !c.callShaped(lhs) && !c.callShaped(rhs) || c.shiftShaped(lhs) || c.shiftShaped(rhs) || c.shiftContext(want) != 0 {
		return 0, 0, false
	}
	plain := func(n syntax.NodeID) TypeID { return c.readThrough(c.vars.resolve(c.synthRead(n))) }
	if c.callShaped(lhs) && !c.callShaped(rhs) {
		r = plain(rhs)
		if tt.IsFloat(r) {
			return c.withFloat(lhs, r), r, true
		}
		return plain(lhs), r, true
	}
	l = plain(lhs)
	if tt.IsFloat(l) {
		return l, c.withFloat(rhs, l), true
	}
	return l, plain(rhs), true
}

// floatArithmetic reports arithmetic over calls whose result is expected to be a float, which both operands then share.
func (c *checker) floatArithmetic(n syntax.NodeID, want TypeID) bool {
	if c.t.Kind(n) != syntax.Binary || !c.r.Types.IsFloat(c.vars.resolve(want)) || !c.callShaped(n) {
		return false
	}
	switch c.t.View(n).AsBinary().Op().Kind() {
	case token.Plus, token.Minus, token.Star, token.Slash, token.Percent:
		return true
	}
	return false
}
