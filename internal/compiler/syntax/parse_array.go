package syntax

import "kigumi/internal/lang/token"

// arrayType parses the type `[T; N]`.
func (p *parser) arrayType() NodeID {
	open := p.advance()
	p.skipNewlines()
	elem := p.typ()
	p.skipNewlines()
	if !p.eat(token.Semicolon) {
		p.errorf("expected `;` after the element type of `[T; N]`, found %s", p.describe())
		p.skipToBracket()
		return p.node2(TypeArray, open, elem, 0)
	}
	p.skipNewlines()
	n := p.typ()
	p.skipNewlines()
	if !p.eat(token.RBracket) {
		p.errorf("expected `]` after the length of `[T; N]`, found %s; a length is a literal, a const name or a const parameter", p.describe())
		p.skipToBracket()
	}
	return p.node2(TypeArray, open, elem, n)
}

// arrayLit parses `[a, b, c]` and `[v; N]` as a call whose callee is the ArrayCtor at `[`.
func (p *parser) arrayLit() NodeID {
	saved := p.noRecordLit
	p.noRecordLit = false
	defer func() { p.noRecordLit = saved }()
	open := p.pos
	if p.bracketHasSemicolon() {
		p.advance()
		p.skipNewlines()
		value := p.expr()
		p.skipNewlines()
		if !p.eat(token.Semicolon) {
			p.errorf("expected `;` after the value of `[value; N]`, found %s; a list is `[a, b, c]` with no `;`", p.describe())
			p.skipToBracket()
			return p.node2(CallExpr, open, p.node1(ArrayCtor, open, 0), p.tree.addList(List, open, []NodeID{value}))
		}
		p.skipNewlines()
		n := p.expr()
		p.skipNewlines()
		p.expect(token.RBracket)
		return p.node2(CallExpr, open, p.node1(ArrayCtor, open, n), p.tree.addList(List, open, []NodeID{value}))
	}
	var items []NodeID
	p.layoutList(token.LBracket, token.RBracket, func() {
		items = append(items, p.expr())
	})
	return p.node2(CallExpr, open, p.node1(ArrayCtor, open, 0), p.tree.addList(List, open, items))
}

// bracketHasSemicolon reports a `;` directly inside the `[` at the cursor, which makes it the repeat form.
// Nested delimiters are skipped through the matching-closer table so deeply nested arrays stay linear.
func (p *parser) bracketHasSemicolon() bool {
	for i := int(p.pos) + 1; i < len(p.toks); {
		switch p.toks[i].Kind {
		case token.LBracket, token.LParen, token.LBrace:
			if i < len(p.closer) && p.closer[i] > uint32(i) {
				i = int(p.closer[i]) + 1
			} else {
				return false
			}
		case token.RBracket, token.RParen, token.RBrace:
			return false
		case token.Semicolon:
			return true
		case token.EOF:
			return false
		default:
			i++
		}
	}
	return false
}

// arrayHead parses the `[T; N]` that heads a receiver or the prelude's type declaration; each part
// is a GenericParam (`T: Bound`, `N` or `const N: usize`), and a receiver may be the bare `[]`.
func (p *parser) arrayHead(bare bool) (open uint32, elem, n NodeID) {
	open = p.expect(token.LBracket)
	if bare && p.eat(token.RBracket) {
		return open, 0, 0
	}
	if !p.atBinder() {
		return open, p.binderError(), 0
	}
	elem = p.genericParam()
	if !p.eat(token.Semicolon) {
		p.errorf("expected `;` after the element parameter of `[T; N]`, found %s", p.describe())
		p.skipToBracket()
		return open, elem, 0
	}
	if !p.atBinder() {
		return open, elem, p.binderError()
	}
	n = p.genericParam()
	p.expect(token.RBracket)
	return open, elem, n
}

func (p *parser) atBinder() bool { return p.at(token.Ident) || p.at(token.KwConst) }

// binderError reports a receiver like `[u8; 32]`: a receiver names the parameters it binds.
func (p *parser) binderError() NodeID {
	p.errorf("a receiver binds the parameters of `[T; N]` by name, as in `fn [T; N].name`, found %s", p.describe())
	p.skipToBracket()
	return 0
}

// skipToBracket resynchronizes after a malformed `[T; N]` at its `]`, staying on the line.
func (p *parser) skipToBracket() {
	depth := 0
	for !p.at(token.EOF) && !(depth == 0 && p.at(token.Newline)) {
		switch p.tok().Kind {
		case token.LBrace, token.LParen, token.LBracket:
			depth++
		case token.RBrace, token.RParen, token.RBracket:
			if depth == 0 {
				p.eat(token.RBracket)
				return
			}
			depth--
		}
		p.pos++
	}
}
