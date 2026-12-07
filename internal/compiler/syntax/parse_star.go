package syntax

import (
	"strings"

	"kigumi/internal/lang/token"
)

// rejectStarContinuation reports once an operator name the lexer cut at a `*` (`**`, `+*`, `<*>`) and skips the rest.
func (p *parser) rejectStarContinuation(name uint32) {
	if p.tok().HasSpaceBefore() || !strings.HasPrefix(p.text(), "*") {
		return
	}
	span := p.toks[name].Span
	for !p.tok().HasSpaceBefore() && (isOperatorToken(p.tok().Kind) || p.tok().Kind.IsCompoundAssign()) {
		span.End = p.tok().Span.End
		p.advance()
	}
	p.errorAt(span, "`*` cannot follow another character in an operator token")
}

// gluedDeref reports `*&x` and `*-r`, whose `*` the lexer keeps in one operator token with what follows.
func (p *parser) gluedDeref() NodeID {
	text := p.text()
	help := "write `* " + text[1:] + "` with a space"
	if int(p.pos)+1 < len(p.toks) && p.toks[p.pos+1].Kind == token.Ident && !p.toks[p.pos+1].HasSpaceBefore() {
		help = "write `* " + text[1:] + p.toks[p.pos+1].Text(p.tree.File.Src) + "`"
	}
	p.errorHelp(p.tok().Span, help+"; an operator token that starts with `*` is read whole", "expected expression, found %s", p.describe())
	p.advance()
	return p.unary()
}
