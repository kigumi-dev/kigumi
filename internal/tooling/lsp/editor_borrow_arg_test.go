package lsp_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"
)

func TestEditorRejectsATypeParameterTakingABorrow(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "main"), 0o755)
	src := "fn id[T](x: T) -> T {\n    x\n}\n\nfn keep(n: &Int) {\n    let m = id(n)\n}\n\nfn main() -> Void! {\n    let k = 1\n    keep(&k)\n}\n"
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
	errs := errorsOf(last)
	if len(errs) != 1 || errs[0].Code != protocol.String("E2328") || errs[0].Range.Start.Line != 5 || !strings.Contains(fmt.Sprint(errs[0].Message), "type parameter `T` of `id` cannot be `&Int`") {
		t.Fatalf("want one E2328 at the call that instantiates `T` with a borrow, got %+v", last)
	}
}
