package syntax

import "kigumi/internal/lang/token"

// fnTypeNames collects the parameter names of one fn type. A mixed list is
// reported once and its names are dropped.
type fnTypeNames struct {
	items []NodeID
	seen  map[string]bool
	named bool
	count int
	mixed bool
	errs  int
}

// fnTypeParamName consumes an optional `name:` before a parameter type and returns
// the name node, or 0 when the parameter is positional.
func (p *parser) fnTypeParamName() NodeID {
	if !(p.at(token.Ident) || p.tok().Kind.IsKeyword()) || p.peek(1) != token.Colon {
		return 0
	}
	if p.tok().Kind != token.Ident {
		p.errorf("a function type parameter name must be an identifier, found `%s`", p.text())
	}
	name := p.leaf(Ident, p.advance())
	p.advance()
	return name
}

// add records one parameter whose type is typ.
func (n *fnTypeNames) add(p *parser, name, typ NodeID) {
	named := name != 0
	if n.count == 0 {
		n.named = named
	} else if named != n.named && !n.mixed {
		n.mixed = true
		if p.bag.Len() > n.errs {
			return
		}
		at := typ
		if named {
			at = name
		}
		p.errorAt(p.tree.Span(at), "a function type names all of its parameters or none of them")
	}
	n.count++
	if !named {
		return
	}
	if text := p.tree.TokText(p.tree.nodes[name].Tok); text != "_" {
		if n.seen[text] {
			p.errorAt(p.tree.Span(name), "duplicate parameter name `%s` in a function type", text)
		}
		n.seen[text] = true
	}
	n.items = append(n.items, name)
}
