package lsp_test

import (
	"strings"
	"testing"

	"go.lsp.dev/protocol"
)

func testPos(t *testing.T, src, needle string, nth, offset int) protocol.Position {
	t.Helper()
	at := -1
	for i := 0; i <= nth; i++ {
		next := strings.Index(src[at+1:], needle)
		if next < 0 {
			t.Fatalf("%q occurs fewer than %d times", needle, nth+1)
		}
		at += next + 1
	}
	at += offset
	line := strings.Count(src[:at], "\n")
	return protocol.Position{Line: uint32(line), Character: uint32(at - (strings.LastIndex(src[:at], "\n") + 1))}
}

func TestTupleProjectionReferencesAndDefinition(t *testing.T) {
	src := "fn f(p: (Int, Int), q: Option[(Int, Int)]) -> Int {\n    p.0 + p._0 + (q?.0 || 0)\n}\n"
	s, ctx, doc, _ := openModule(t, src)
	dot0 := testPos(t, src, "p.0", 0, 2)
	under0 := testPos(t, src, "p._0", 0, 2)
	opt0 := testPos(t, src, "q?.0", 0, 3)
	params := at(doc, dot0.Line, dot0.Character)
	refs, err := s.References(ctx, &protocol.ReferenceParams{TextDocumentPositionParams: params, Context: protocol.ReferenceContext{IncludeDeclaration: true}})
	if err != nil {
		t.Fatal(err)
	}
	var local []protocol.Location
	for _, r := range refs {
		if r.URI == doc {
			local = append(local, r)
		}
	}
	if len(local) != 3 {
		t.Fatalf("local references = %+v, want p.0, p._0 and q?.0", local)
	}
	for _, want := range []struct {
		pos  protocol.Position
		span uint32
	}{{dot0, 1}, {under0, 2}, {opt0, 1}} {
		found := false
		for _, r := range local {
			end := protocol.Position{Line: want.pos.Line, Character: want.pos.Character + want.span}
			if r.Range.Start == want.pos && r.Range.End == end {
				found = true
			}
		}
		if !found {
			t.Errorf("reference %+v missing from %+v", want.pos, local)
		}
	}
	// The optional-chain spelling resolves the same field entity.
	optRefs, err := s.References(ctx, &protocol.ReferenceParams{TextDocumentPositionParams: at(doc, opt0.Line, opt0.Character), Context: protocol.ReferenceContext{IncludeDeclaration: true}})
	if err != nil {
		t.Fatal(err)
	}
	optLocal := 0
	for _, r := range optRefs {
		if r.URI == doc {
			optLocal++
		}
	}
	if optLocal != 3 {
		t.Fatalf("references from q?.0 = %+v, want 3 local", optRefs)
	}
	hover := func(pos protocol.Position) string {
		h, err := s.Hover(ctx, &protocol.HoverParams{TextDocumentPositionParams: at(doc, pos.Line, pos.Character)})
		if err != nil || h == nil {
			t.Fatalf("hover at %+v: %v %+v", pos, err, h)
		}
		return h.Contents.(*protocol.MarkupContent).Value
	}
	if h0, h1 := hover(dot0), hover(under0); h0 != h1 || !strings.Contains(h0, "field _0:") {
		t.Fatalf("hover spellings differ: %q vs %q", h0, h1)
	}
	for _, pos := range []protocol.Position{dot0, under0, opt0} {
		def, err := s.Definition(ctx, &protocol.DefinitionParams{TextDocumentPositionParams: at(doc, pos.Line, pos.Character)})
		if err != nil || def != nil {
			t.Fatalf("predeclared tuple field definition at %+v = %+v, err=%v", pos, def, err)
		}
	}
}
