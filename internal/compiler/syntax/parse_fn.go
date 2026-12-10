package syntax

import "kigumi/internal/lang/token"

func (p *parser) fnDecl(pf prefix) NodeID {
	tok := p.expect(token.KwFn)
	recv, name := p.fnName()
	var generics NodeID
	if p.at(token.LBracket) {
		generics = p.genericParams()
	}
	params := p.params()
	var ret NodeID
	arrow := p.eat(token.Arrow)
	if arrow {
		ret = p.typ()
	}
	if p.at(token.Bang) {
		p.advance()
		if arrow {
			pf.mods |= ModStrayBang
		} else {
			pf.mods |= ModBareErr
		}
	}
	var body NodeID
	if p.at(token.LBrace) {
		body = p.block()
	}
	p.addDefaultThunks(pf.mods, name, recv, generics, params)
	return p.tree.addRec(FnDecl, tok, []uint32{
		pf.doc, uint32(p.attrList(pf)), pf.mods, uint32(pf.vis), uint32(recv), name,
		uint32(generics), uint32(params), uint32(ret), uint32(body),
	})
}

// fnName parses `name`, `Type.name`, `Type[T].name`, `[T; N].name` or `Type.+^`. A `[` after
// the first identifier is a receiver binder only if `.` follows the `]`,
// disambiguating it from the method's own type parameters: `fn Array[T].map[U](...)`.
func (p *parser) fnName() (recv NodeID, name uint32) {
	if p.at(token.LBracket) {
		open, elem, n := p.arrayHead(true)
		return p.node2(TypeArray, open, elem, n), p.methodName()
	}
	first := p.expect(token.Ident)
	if p.at(token.LBracket) && p.bracketFollowedByDot() {
		// Receiver binders may carry method-level bounds: `Array[T: Eq].contains`.
		recv = p.node2(TypePath, first, p.singlePath(first), p.genericParams())
	} else if p.at(token.Dot) {
		recv = p.node2(TypePath, first, p.singlePath(first), 0)
	} else {
		return 0, first
	}
	return recv, p.methodName()
}

func (p *parser) methodName() uint32 {
	p.expect(token.Dot)
	if p.at(token.Ident) {
		return p.advance()
	}
	if isOperatorToken(p.tok().Kind) {
		name := p.advance()
		p.rejectStarContinuation(name)
		return name
	}
	p.errorf("expected method name or operator after `.`, found %s", p.describe())
	return p.pos
}

func (p *parser) singlePath(tok uint32) NodeID {
	path := p.tree.add(rawNode{Kind: Path, Tok: tok, Lhs: uint32(len(p.tree.extra)), Rhs: uint32(len(p.tree.extra)) + 1})
	p.tree.extra = append(p.tree.extra, tok)
	return path
}

func (p *parser) bracketFollowedByDot() bool {
	depth := 0
	for i := p.pos; int(i) < len(p.toks); i++ {
		switch p.toks[i].Kind {
		case token.LBracket:
			depth++
		case token.RBracket:
			depth--
			if depth == 0 {
				j := p.nextSignificant(i + 1)
				return int(j) < len(p.toks) && p.toks[j].Kind == token.Dot
			}
		case token.Newline:
			if depth == 0 {
				return false
			}
		case token.EOF, token.LBrace:
			return false
		}
	}
	return false
}

func isOperatorToken(k token.Kind) bool {
	switch k {
	case token.Operator, token.Plus, token.Minus, token.Star, token.Slash, token.Percent,
		token.Amp, token.Pipe, token.Caret, token.Shl, token.Shr, token.Bang, token.Tilde,
		token.EqEq, token.NotEq, token.Lt, token.LtEq, token.Gt, token.GtEq:
		return true
	}
	return false
}

func (p *parser) genericParams() NodeID {
	var items []NodeID
	tok := p.layoutList(token.LBracket, token.RBracket, func() {
		if p.at(token.Lifetime) {
			items = append(items, p.nodeFlag(GenericParam, p.advance(), FlagLifetime, 0))
			return
		}
		items = append(items, p.genericParam())
	})
	return p.tree.addList(List, tok, items)
}

// genericParam parses `T`, `T: A + B` or `const N: usize`.
func (p *parser) genericParam() NodeID {
	if p.eat(token.KwConst) {
		name := p.expect(token.Ident)
		p.expect(token.Colon)
		return p.nodeFlag(GenericParam, name, FlagConst, p.typ())
	}
	name := p.expect(token.Ident)
	if !p.eat(token.Colon) {
		return p.nodeFlag(GenericParam, name, 0, 0)
	}
	types := []NodeID{p.typ()}
	for p.eat(token.Plus) {
		types = append(types, p.typ())
	}
	return p.nodeFlag(GenericParam, name, 0, p.tree.addList(List, name, types))
}

func (p *parser) params() NodeID {
	var items []NodeID
	tok := p.layoutList(token.LParen, token.RParen, func() {
		items = append(items, p.param())
	})
	return p.tree.addList(List, tok, items)
}

func (p *parser) param() NodeID {
	var attrs []NodeID
	for p.at(token.At) {
		attrs = append(attrs, p.attr())
	}
	var flags uint32
	if p.at(token.Ellipsis) {
		tok := p.advance()
		return p.tree.addRec(Param, tok, []uint32{0, FlagVariadic, 0, 0, 0})
	}
	if p.eat(token.KwMut) {
		flags |= FlagMut
	} else if p.eat(token.KwMove) {
		flags |= FlagMove
	}
	if p.atIdent("self") {
		tok := p.advance()
		if len(attrs) > 0 {
			p.errorAt(p.tree.Span(attrs[0]), "attributes cannot be applied to `self`")
		}
		return p.tree.addRec(Param, tok, []uint32{0, flags | FlagSelf, 0, 0, 0})
	}
	if flags&FlagMove != 0 {
		p.errorf("`move` is only allowed on `self`")
	}
	name := p.expect(token.Ident)
	p.expect(token.Colon)
	if p.eat(token.Ellipsis) {
		flags |= FlagVariadic
	}
	typ, esc := p.escapableType()
	if esc {
		flags |= FlagEscaping
	}
	var attrList NodeID
	if len(attrs) > 0 {
		attrList = p.tree.addList(List, p.tree.nodes[attrs[0]].Tok, attrs)
	}
	var def NodeID
	if p.eat(token.Assign) {
		p.skipNewlinesAfterAssign()
		def = p.expr()
	}
	return p.tree.addRec(Param, name, []uint32{uint32(attrList), flags, uint32(typ), uint32(def), 0})
}

func (p *parser) interfaceDecl(pf prefix) NodeID {
	tok := p.expect(token.KwInterface)
	name := p.expect(token.Ident)
	var generics NodeID
	if p.at(token.LBracket) {
		generics = p.genericParams()
	}
	members := p.declBlock()
	return p.tree.addRec(InterfaceDecl, tok, []uint32{
		pf.doc, uint32(p.attrList(pf)), uint32(pf.vis), name, uint32(generics), uint32(members),
	})
}
