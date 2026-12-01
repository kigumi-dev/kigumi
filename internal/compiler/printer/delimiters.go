package printer

import "kigumi/internal/lang/token"

// indexDelimiters records each open delimiter's matching closer, the nesting
// depth before every token, and the openers at each depth. Printer queries
// then resolve a node's closing delimiters without rescanning its whole span.
func (p *printer) indexDelimiters() {
	p.closing = make([]uint32, len(p.t.Toks))
	p.depth = make([]uint32, len(p.t.Toks))
	var stack []uint32
	depth := 0
	for i, tk := range p.t.Toks[:p.eof()] {
		p.depth[i] = uint32(depth)
		switch tk.Kind {
		case token.LParen, token.LBracket, token.LBrace:
			for len(p.openers) <= depth {
				p.openers = append(p.openers, nil)
			}
			p.openers[depth] = append(p.openers[depth], uint32(i))
			stack = append(stack, uint32(i))
			depth++
		case token.RParen, token.RBracket, token.RBrace:
			if len(stack) > 0 {
				p.closing[stack[len(stack)-1]] = uint32(i)
				stack = stack[:len(stack)-1]
			}
			if depth > 0 {
				depth--
			}
		}
	}
}
