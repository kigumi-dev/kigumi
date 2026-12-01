package printer

import (
	"sort"

	"kigumi/internal/lang/token"
)

// commentIndex lists the comment token indices by the question the printer
// asks about them. Ranges are otherwise scanned from a cursor that does not
// advance in files without comments, which made every query walk from the top
// of the file.
type commentIndex struct {
	all            []uint32 // Comment, BlockComment and DocComment
	line           []uint32 // Comment
	lineStartBlock []uint32 // BlockComment at the start of its line
	block          []uint32 // BlockComment
}

func (p *printer) indexComments() {
	toks := p.t.Toks
	for i, tk := range toks {
		switch tk.Kind {
		case token.Comment:
			p.comments.all = append(p.comments.all, uint32(i))
			p.comments.line = append(p.comments.line, uint32(i))
		case token.DocComment:
			p.comments.all = append(p.comments.all, uint32(i))
		case token.BlockComment:
			p.comments.all = append(p.comments.all, uint32(i))
			p.comments.block = append(p.comments.block, uint32(i))
			if i == 0 || toks[i-1].Kind == token.Newline {
				p.comments.lineStartBlock = append(p.comments.lineStartBlock, uint32(i))
			}
		}
	}
}

// firstIn is the first index in sorted at or after from, or len(sorted).
func firstIn(sorted []uint32, from uint32) int {
	return sort.Search(len(sorted), func(i int) bool { return sorted[i] >= from })
}

// existsIn reports an index in sorted within [from, to).
func existsIn(sorted []uint32, from, to uint32) bool {
	i := firstIn(sorted, from)
	return i < len(sorted) && sorted[i] < to
}
