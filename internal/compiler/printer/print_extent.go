package printer

import (
	"sort"

	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/token"
)

func (p *printer) closingBrace(id syntax.NodeID) uint32 {
	first := p.firstTok(id)
	if p.t.Toks[first].Kind == token.LBrace && p.closing[first] != 0 {
		return p.closing[first]
	}
	start := p.t.Span(id).Start
	depth := 0
	for i, tk := range p.t.Toks {
		if tk.Kind == token.EOF {
			break
		}
		if tk.Start < start {
			continue
		}
		switch tk.Kind {
		case token.LBrace:
			depth++
		case token.RBrace:
			if depth--; depth == 0 {
				return uint32(i)
			}
		}
	}
	return uint32(len(p.t.Toks))
}

func (p *printer) emptyBlock(id syntax.NodeID) {
	closing := p.closingBrace(id)
	if !p.hasCommentBefore(closing) {
		p.write("{}")
		return
	}
	p.write("{")
	p.openBraceComment(p.firstTok(id))
	p.indent++
	p.flushDocComments(closing)
	p.indent--
	p.write("}")
}

func (p *printer) hasCommentBefore(limit uint32) bool {
	return existsIn(p.comments.all, uint32(p.cm.next), limit)
}

// A node's span can stop before the closing delimiters of its last call or block.
func (p *printer) lastTok(s syntax.NodeID) uint32 {
	sp := p.t.Span(s)
	toks := p.t.Toks[:p.eof()]
	first := sort.Search(len(toks), func(i int) bool { return toks[i].Start >= sp.Start })
	end := sort.Search(len(toks), func(i int) bool { return toks[i].End > sp.End })
	if first >= end {
		return 0
	}
	last := uint32(end - 1)
	// A defined type's path can swallow the newline and comment that follow it.
	for last > uint32(first) && (toks[last].Kind == token.Newline || toks[last].Kind.IsTrivia()) {
		last--
	}
	// The node's own tokens end at last. When its span stopped inside a
	// delimiter group, the answer is that group's closer: the enclosing
	// opener at the node's starting depth. depth/openers make that an O(log n)
	// lookup instead of a walk across the span from first.
	base := p.depth[first]
	after := p.depth[last]
	switch toks[last].Kind {
	case token.LParen, token.LBracket, token.LBrace:
		after++
	case token.RParen, token.RBracket, token.RBrace:
		if after > 0 {
			after--
		}
	}
	if after <= base || int(base) >= len(p.openers) {
		return last
	}
	list := p.openers[base]
	j := sort.Search(len(list), func(i int) bool { return list[i] > last }) - 1
	if j >= 0 {
		if close := p.closing[list[j]]; close != 0 {
			return close
		}
	}
	return last
}

// firstTok is the first non-trivia token of a node, counting the doc
// comment lines that the node's doc slot points at.
func (p *printer) firstTok(id syntax.NodeID) uint32 {
	if doc := p.t.View(id).AsDecl().Doc(); doc.Valid() {
		return syntax.FirstDocTok(p.t, doc.Index())
	}
	sp := p.t.Span(id)
	toks := p.t.Toks[:p.eof()+1]
	i := sort.Search(len(toks), func(i int) bool { return toks[i].Start >= sp.Start })
	for i < len(toks) && (toks[i].Kind == token.Newline || toks[i].Kind == token.BOF) {
		i++
	}
	if i >= len(toks) {
		return uint32(len(p.t.Toks))
	}
	return uint32(i)
}

// eof is the index of the EOF token; import path segments are synthetic tokens appended after it.
func (p *printer) eof() int {
	if p.eofIdx == 0 {
		p.eofIdx = len(p.t.Toks) - 1
		for i, tk := range p.t.Toks {
			if tk.Kind == token.EOF {
				p.eofIdx = i
				break
			}
		}
	}
	return p.eofIdx
}
