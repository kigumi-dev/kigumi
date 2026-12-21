package syntax

import "kigumi/internal/lang/token"

// escapableType parses a parameter type, where `escaping` is a contextual keyword before a type.
// It reports whether `escaping` was written before a non-fn type; before a fn type it sets the fn type's flag.
func (p *parser) escapableType() (NodeID, bool) {
	if !p.enterDepth() {
		return 0, false
	}
	defer p.exitDepth()
	if !p.atIdent("escaping") {
		return p.typPostfix(p.typPrimary()), false
	}
	switch next := p.peek(1); {
	case isFnTypeStart(next):
		p.advance()
		return p.typPostfix(p.fnType(true)), false
	case isTypeStart(next):
		p.advance()
		return p.typPostfix(p.typPrimary()), true
	}
	return p.typPostfix(p.typPrimary()), false
}

func isTypeStart(k token.Kind) bool {
	switch k {
	case token.Ident, token.Star, token.Amp, token.LParen:
		return true
	}
	return false
}

func isFnTypeStart(k token.Kind) bool {
	switch k {
	case token.KwPure, token.KwNoalloc, token.KwUnsafe, token.KwFn, token.KwAsync, token.KwExtern:
		return true
	}
	return false
}

// fnTypeAhead reports whether the current tokens open a function type:
// optional modifiers and an ABI followed by `fn`. `unsafe` and `pure` also
// start block expressions, so bracket items need this lookahead to keep them.
func (p *parser) fnTypeAhead() bool {
	i := 0
	for {
		switch p.peek(i) {
		case token.KwPure:
			i++
			if p.peek(i) == token.Question {
				i++
			}
		case token.KwNoalloc, token.KwUnsafe, token.KwAsync:
			i++
		case token.KwExtern:
			i++
			if p.peek(i) != token.LParen {
				return false
			}
			i++
			if p.peek(i) != token.Ident {
				return false
			}
			i++
			if p.peek(i) != token.RParen {
				return false
			}
			i++
		case token.KwFn:
			return true
		default:
			return false
		}
	}
}

// fnType parses `pure noalloc unsafe fn(A, B) -> R`, `pure? fn(A) -> R`
// (effect polymorphism) and `extern(C) fn(A, ...) -> R`. Parameters are all
// `name: A` or all `A`.
func (p *parser) fnType(escaping bool) NodeID {
	start := p.pos
	var mods uint32
	var abi uint32
	for {
		switch {
		case p.at(token.KwPure):
			tok := p.tok()
			p.advance()
			bit := ModPure
			if p.at(token.Question) && !p.tok().HasSpaceBefore() {
				p.advance()
				bit = ModPureVar
			}
			if mods&(ModPure|ModPureVar) != 0 {
				p.warnRedundantModifier(tok.Span)
			}
			mods |= bit
			continue
		case p.at(token.KwNoalloc), p.at(token.KwUnsafe):
			bit := modBit(p.tok().Kind)
			if mods&bit != 0 {
				p.warnRedundantModifier(p.tok().Span)
			}
			mods |= bit
			p.advance()
			continue
		case p.at(token.KwAsync):
			p.errorf("`async fn(...)` is not a first-class function type; call async declarations directly")
			p.advance()
			continue
		case p.at(token.KwExtern):
			p.advance()
			p.expect(token.LParen)
			abi = p.expect(token.Ident)
			p.expect(token.RParen)
			continue
		}
		break
	}
	p.expect(token.KwFn)
	var params []NodeID
	var flags uint32
	if escaping {
		flags |= FlagEscaping
	}
	names := fnTypeNames{seen: map[string]bool{}, errs: p.bag.Len()}
	p.layoutList(token.LParen, token.RParen, func() {
		if flags&FlagVariadic != 0 {
			p.errorf("only the last parameter may be variadic")
		}
		name := p.fnTypeParamName()
		if p.at(token.Ellipsis) {
			flags |= FlagVariadic
			p.advance()
			if p.at(token.RParen) || p.at(token.Comma) {
				if abi == 0 {
					p.errorf("`...` needs an element type outside `extern(C)`: write `fn(...T) -> R`")
				}
				if name != 0 {
					p.errorAt(p.tree.Span(name), "the bare `...` of an `extern(C)` function type takes no name")
				}
				return
			}
			if abi != 0 {
				p.errorf("an `extern(C)` function type takes a bare `...`")
			}
		}
		typ, esc := p.escapableType()
		if esc {
			if len(params) >= MaxEscapingParams {
				p.errorf("`escaping` is supported on at most %d parameters of a fn type", MaxEscapingParams)
			} else {
				flags |= FlagEscapingParam0 << len(params)
			}
		}
		names.add(p, name, typ)
		params = append(params, typ)
	})
	p.expect(token.Arrow)
	ret := p.typ()
	var nameList NodeID
	if len(names.items) > 0 && !names.mixed {
		nameList = p.tree.addList(List, start, names.items)
	}
	return p.tree.addRec(TypeFn, start, []uint32{mods, abi, uint32(p.tree.addList(List, start, params)), flags, uint32(ret), uint32(nameList)})
}
