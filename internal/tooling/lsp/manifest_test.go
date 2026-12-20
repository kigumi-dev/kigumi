package lsp_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"kigumi/internal/toolchain/module"
	"kigumi/internal/tooling/lsp"
)

const validManifest = "Module {\n    name: \"app\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n"

func manifestRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "mod.kg"), []byte(validManifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "main"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "main", "main.kg"), []byte("fn main() -> Void {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func manifestServer(t *testing.T, root string) (*lsp.Server, context.Context, *recorder) {
	t.Helper()
	std, _ := filepath.Abs("../../../std")
	rec := &recorder{}
	ctx := protocol.WithClient(context.Background(), rec)
	s := newServer(std)
	if _, err := s.Initialize(ctx, initParams(uri.File(root))); err != nil {
		t.Fatal(err)
	}
	return s, ctx, rec
}

func TestDidCloseValidManifestClearsDiagnostics(t *testing.T) {
	root := manifestRoot(t)
	s, ctx, rec := manifestServer(t, root)
	s.Initialized(ctx, &protocol.InitializedParams{})
	path := filepath.Join(root, "mod.kg")
	doc := uri.File(path)
	if err := s.DidOpen(ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{URI: doc, Version: 1, Text: validManifest}}); err != nil {
		t.Fatal(err)
	}
	if err := s.DidClose(ctx, &protocol.DidCloseTextDocumentParams{TextDocument: protocol.TextDocumentIdentifier{URI: doc}}); err != nil {
		t.Fatal(err)
	}
	last := lastDiagnostics(rec, doc)
	if last == nil {
		t.Fatal("no diagnostics published while closing the manifest")
	}
	if len(last.Diagnostics) != 0 {
		t.Fatalf("closing a valid manifest published diagnostics: %+v", last.Diagnostics)
	}
}

func TestFrameworkDescriptorDiagnostics(t *testing.T) {
	root := manifestRoot(t)
	fw := filepath.Join(root, module.FrameworkFileName)
	valid := "Framework {\n    name: \"t/fw\"\n    version: \"1\"\n}\nTool {\n    name: \"tool\"\n    program: \"tools/tool.sh\"\n}\n"
	if err := os.WriteFile(fw, []byte(valid), 0o644); err != nil {
		t.Fatal(err)
	}
	s, ctx, rec := manifestServer(t, root)
	doc := uri.File(fw)
	if err := s.DidOpen(ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{URI: doc, Version: 1, Text: valid}}); err != nil {
		t.Fatal(err)
	}
	last := lastDiagnostics(rec, doc)
	if last == nil {
		t.Fatal("no diagnostics published for framework descriptor")
	}
	if len(last.Diagnostics) != 0 {
		t.Fatalf("valid framework descriptor reported diagnostics: %+v", last.Diagnostics)
	}
}
