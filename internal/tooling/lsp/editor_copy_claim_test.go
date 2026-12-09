package lsp_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"
)

func TestEditorReportsACopyOnlyThePlanFinds(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "main"), 0o755)
	src := "type Nm = {\n    pub name String\n    pub mut n Int\n}\n\nnoalloc fn hold(n: Nm) -> Nm {\n    let m = n\n    m\n}\n\nfn main() -> Void! {\n    print \"${hold(Nm { name: \"a\", n: 1 }).n}\"\n}\n"
	path := filepath.Join(root, "main", "main.kg")
	os.WriteFile(path, []byte(src), 0o644)
	std, _ := filepath.Abs("../../../std")
	rec := &recorder{}
	ctx := protocol.WithClient(context.Background(), rec)
	s := newServer(std)
	doc := uri.File(path)
	if _, err := s.Initialize(ctx, initParams(uri.File(root))); err != nil {
		t.Fatal(err)
	}
	s.Initialized(ctx, &protocol.InitializedParams{})
	s.DidOpen(ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{URI: doc, Version: 1, Text: src}})
	var last *protocol.PublishDiagnosticsParams
	for _, p := range rec.published {
		if p.URI == doc {
			last = p
		}
	}
	if last == nil || len(last.Diagnostics) != 1 || last.Diagnostics[0].Code != protocol.String("E1700") || last.Diagnostics[0].Range.Start.Line != 7 {
		t.Fatalf("want one E1700 at the returned copy `m`, got %+v", last)
	}
}
