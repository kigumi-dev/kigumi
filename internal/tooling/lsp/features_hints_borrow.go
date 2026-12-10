package lsp

import (
	"slices"

	"go.lsp.dev/protocol"

	"kigumi/internal/compiler/sem"
	"kigumi/internal/compiler/syntax"
)

// insertedBorrowHints shows the `&` the checker lends a Copy value through, its place or a temporary copy of it,
// which the source leaves out.
func insertedBorrowHints(t *syntax.Tree, info *sem.FileInfo, r protocol.Range) []protocol.InlayHint {
	if info == nil {
		return nil
	}
	var out []protocol.InlayHint
	for n, co := range info.Coerce {
		if !slices.ContainsFunc(co.Steps, insertedBorrow) {
			continue
		}
		pos := position(t.File, t.Span(n).Start)
		if rangeContains(r, pos) {
			out = append(out, protocol.InlayHint{Position: pos, Label: protocol.String("&")})
		}
	}
	slices.SortFunc(out, func(a, b protocol.InlayHint) int {
		switch {
		case positionBefore(a.Position, b.Position):
			return -1
		case positionBefore(b.Position, a.Position):
			return 1
		}
		return 0
	})
	return out
}

func insertedBorrow(s sem.CoStep) bool { return s.Kind == sem.CoLendPlace || s.Kind == sem.CoBorrow }
