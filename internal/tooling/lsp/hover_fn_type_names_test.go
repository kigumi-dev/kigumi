package lsp_test

import (
	"strings"
	"testing"

	"go.lsp.dev/protocol"
)

func TestHoverShowsDeclaredFieldTypes(t *testing.T) {
	src := "type AH = alias fn(req: Int) -> Int\n\ntype M = {\n    pub run fn(ctx: Int, count: Int) -> Int\n    pub pair (Int, Int)\n    pub opt Option[Int]\n    pub nest Array[Array[Int]]\n    pub tail fn(x: Int) -> Array[Int]\n    pub aliased AH\n    pub broken fn(\n        a: Int, // first\n        b: Int,\n    ) -> Int\n}\n\nfn use(m: M) {\n    let _a = m.run\n    let _b = m.pair\n    let _c = m.opt\n    let _d = m.nest\n    let _e = m.tail\n    let _g = m.aliased\n    let _f = m.broken\n}\n"
	s, ctx, doc, _ := openModule(t, src)
	hoverAt := func(pos protocol.TextDocumentPositionParams) string {
		h, err := s.Hover(ctx, &protocol.HoverParams{TextDocumentPositionParams: pos})
		if err != nil {
			t.Fatal(err)
		}
		if h == nil {
			return ""
		}
		return h.Contents.(*protocol.MarkupContent).Value
	}
	for i, want := range []string{
		"field run: fn(ctx: Int, count: Int) -> Int",
		"field pair: (Int, Int)",
		"field opt: Int?",
		"field nest: Array[Array[Int]]",
		"field tail: fn(x: Int) -> Array[Int]",
		"field aliased: fn(Int) -> Int",
		"field broken: fn(a: Int, b: Int) -> Int",
	} {
		if got := hoverAt(at(doc, uint32(16+i), 16)); !strings.Contains(got, want+"\n") {
			t.Errorf("hover on line %d: want %q in %q", 16+i, want, got)
		}
	}
}
