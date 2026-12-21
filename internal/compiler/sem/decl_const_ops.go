package sem

import (
	"math/big"
	"strings"

	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/token"
)

func (r *Result) constUnary(f FileID, n syntax.NodeID, op token.Kind, v constValue) (constValue, bool) {
	switch {
	case op == token.Minus && v.Kind == constInt:
		return r.typedConstInt(f, n, new(big.Int).Neg(v.Int), v.Typ)
	case op == token.Minus && v.Kind == constFloat:
		return constValue{Kind: constFloat, Typ: v.Typ, Float: new(big.Float).Neg(v.Float)}, true
	case op == token.Bang && v.Kind == constBool:
		return constValue{Kind: constBool, Bool: !v.Bool}, true
	case op == token.Tilde && v.Kind == constInt:
		z := new(big.Int).Not(v.Int)
		if v.Typ != 0 && !r.Types.IsSigned(v.Typ) {
			z.Add(z, new(big.Int).Lsh(big.NewInt(1), uint(r.Types.Width(v.Typ))))
		}
		return r.typedConstInt(f, n, z, v.Typ)
	}
	r.errAt(f, n, cConstNotComptime, "this operator")
	return constValue{}, false
}

func (r *Result) constBinary(f FileID, n syntax.NodeID, op token.Kind, a, b constValue) (constValue, bool) {
	fail := func() (constValue, bool) {
		r.errAt(f, n, cConstNotComptime, "this operator")
		return constValue{}, false
	}
	if op == token.Shl || op == token.Shr {
		return r.constShift(f, n, op, a, b)
	}
	if a.Kind == constInt && b.Kind == constInt {
		x, y := a.Int, b.Int
		if op == token.Star && constProductTooWide(x, y) {
			r.errAt(f, n, cConstTooLarge, maxConstBits)
			return constValue{}, false
		}
		z := new(big.Int)
		typ := a.Typ
		if typ == 0 {
			typ = b.Typ
		} else if b.Typ != 0 && b.Typ != typ {
			r.errAt(f, n, cTypeMismatch, typ, b.Typ)
			return constValue{}, false
		}
		switch op {
		case token.Plus:
			z.Add(x, y)
		case token.Minus:
			z.Sub(x, y)
		case token.Star:
			z.Mul(x, y)
		case token.Slash, token.Percent:
			if y.Sign() == 0 {
				r.errAt(f, r.tree(f).View(n).AsBinary().Right().ID(), cConstDivZero)
				return constValue{}, false
			}
			if op == token.Percent && y.Cmp(big.NewInt(-1)) == 0 && typ != 0 && r.Types.IsSigned(typ) {
				limit := new(big.Int).Lsh(big.NewInt(1), uint(r.Types.Width(typ)-1))
				if x.Cmp(new(big.Int).Neg(limit)) == 0 {
					r.errAt(f, n, cConstOverflow)
					return constValue{}, false
				}
			}
			if op == token.Slash {
				z.Quo(x, y)
			} else {
				z.Rem(x, y)
			}
		case token.Amp:
			z.And(x, y)
		case token.Pipe:
			z.Or(x, y)
		case token.Caret:
			z.Xor(x, y)
		case token.EqEq, token.NotEq, token.Lt, token.LtEq, token.Gt, token.GtEq:
			return constValue{Kind: constBool, Bool: compareResult(op, x.Cmp(y))}, true
		default:
			return fail()
		}
		return r.typedConstInt(f, n, z, typ)
	}
	if isConstNumber(a) && isConstNumber(b) {
		return r.constFloatBinary(f, n, op, a, b, 0)
	}
	if a.Kind == constBool && b.Kind == constBool {
		switch op {
		case token.AndAnd:
			return constValue{Kind: constBool, Bool: a.Bool && b.Bool}, true
		case token.OrOr:
			return constValue{Kind: constBool, Bool: a.Bool || b.Bool}, true
		case token.EqEq:
			return constValue{Kind: constBool, Bool: a.Bool == b.Bool}, true
		case token.NotEq:
			return constValue{Kind: constBool, Bool: a.Bool != b.Bool}, true
		}
	}
	if (a.Kind == constString && b.Kind == constString) || (a.Kind == constBytes && b.Kind == constBytes) {
		if a.Kind == constString && op == token.Plus {
			return constValue{Kind: constString, Str: a.Str + b.Str}, true
		}
		// String and Bytes order by their bytes, as `compareTo` does at runtime; Go's string
		// comparison is the same unsigned lexicographic order.
		if compareOp(op) {
			return constValue{Kind: constBool, Bool: compareResult(op, strings.Compare(a.Str, b.Str))}, true
		}
	}
	if a.Kind == constChar && b.Kind == constChar {
		switch op {
		case token.EqEq, token.NotEq, token.Lt, token.LtEq, token.Gt, token.GtEq:
			return constValue{Kind: constBool, Bool: compareResult(op, cmpRune(a.Char, b.Char))}, true
		}
	}
	return fail()
}

// cmpRune compares Char values by scalar value, the order the runtime's
// Char.compareTo and its comparison operators use.
func cmpRune(a, b rune) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// floatPrec is the mantissa width the declared float type keeps; an untyped expression defaults to Float.
func floatPrec(tt *TypeTable, typ TypeID) uint {
	if typ != 0 && tt.IsFloat(typ) && tt.Width(typ) == 32 {
		return 24
	}
	return 53
}

func toFloat(v constValue) *big.Float {
	if v.Kind == constFloat {
		return v.Float
	}
	return new(big.Float).SetPrec(256).SetInt(v.Int)
}

func compareResult(op token.Kind, c int) bool {
	switch op {
	case token.EqEq:
		return c == 0
	case token.NotEq:
		return c != 0
	case token.Lt:
		return c < 0
	case token.LtEq:
		return c <= 0
	case token.Gt:
		return c > 0
	}
	return c >= 0
}
