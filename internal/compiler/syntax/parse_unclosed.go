package syntax

import "kigumi/internal/lang/token"

func openerOf(closer token.Kind) (token.Kind, bool) {
	switch closer {
	case token.RParen:
		return token.LParen, true
	case token.RBrace:
		return token.LBrace, true
	case token.RBracket:
		return token.LBracket, true
	}
	return 0, false
}

// openBrackets is a persistent stack (up[i] links opener i to the entry below, all stored plus one) so a snapshot is cheap and an interpolation can restore it.
type openBrackets struct {
	up      []uint32
	top     uint32
	scanned uint32
}

func (p *parser) unclosedOpener(closer token.Kind) (uint32, bool) {
	want, ok := openerOf(closer)
	if !ok {
		return 0, false
	}
	o := &p.open
	if p.pos < o.scanned {
		*o = openBrackets{}
	}
	if len(o.up) < len(p.toks) {
		o.up = append(o.up, make([]uint32, len(p.toks)-len(o.up))...)
	}
	for ; o.scanned < p.pos && int(o.scanned) < len(p.toks); o.scanned++ {
		switch p.toks[o.scanned].Kind {
		case token.LParen, token.LBracket, token.LBrace:
			o.up[o.scanned] = o.top
			o.top = o.scanned + 1
		case token.RParen, token.RBracket, token.RBrace:
			if o.top > 0 {
				o.top = o.up[o.top-1]
			}
		}
	}
	for j := o.top; j > 0; j = o.up[j-1] {
		if p.toks[j-1].Kind == want {
			return j - 1, true
		}
	}
	return 0, false
}
