package syntax

import "kigumi/internal/lang/token"

// ArrayTypeName is how docs and symbols name the fixed-size array type, whose head has no identifier.
const ArrayTypeName = "[T; N]"

// RecvOwner names the type a receiver belongs to: `Array` for `Array[T]`, ArrayTypeName for `[T; N]`.
func RecvOwner(recv TypeExprView) string {
	if recv.Kind() == TypeArray {
		return ArrayTypeName
	}
	return recv.AsTypePath().Path().Join(".")
}

// IsArrayHead reports a type declaration headed `[T; const N: usize]` instead of a name.
func IsArrayHead(t *Tree, decl NodeID) bool {
	return t.Kind(decl) == TypeDecl && t.Toks[t.View(decl).AsTypeDecl().Name().Index()].Kind == token.LBracket
}

// ArrayLiteralText is the source of an array literal call, `[a, b]` or `[v; N]`, through its closing bracket.
func ArrayLiteralText(t *Tree, n NodeID) (string, bool) {
	if t.Kind(n) != CallExpr || t.View(n).AsCall().Callee().Kind() != ArrayCtor {
		return "", false
	}
	open := t.nodes[n].Tok
	depth := 0
	for i := open; int(i) < len(t.Toks); i++ {
		switch t.Toks[i].Kind {
		case token.LBracket, token.LParen, token.LBrace:
			depth++
		case token.RBracket, token.RParen, token.RBrace:
			if depth--; depth == 0 {
				return string(t.File.Src[t.Toks[open].Start:t.Toks[i].End]), true
			}
		case token.EOF:
			return "", false
		}
	}
	return "", false
}
