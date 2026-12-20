package lsp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"kigumi/internal/toolchain/module"
	"kigumi/internal/toolchain/workspace"
)

type workspaceRecorder struct {
	protocol.UnimplementedClient
	diagnostics map[uri.URI][]protocol.Diagnostic
}

func (r *workspaceRecorder) PublishDiagnostics(_ context.Context, p *protocol.PublishDiagnosticsParams) error {
	r.diagnostics[p.URI] = p.Diagnostics
	return nil
}

func workspaceFile(t *testing.T, root, path, text string) string {
	t.Helper()
	path = filepath.Join(root, path)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func editorWorkspaceFixture(t *testing.T) (string, *Server, context.Context, *workspaceRecorder) {
	t.Helper()
	root := t.TempDir()
	workspaceFile(t, root, "workspace.kg", "Workspace { format: \"1\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\nMember { path: \"app\" }\nMember { path: \"lib\" }\n")
	workspaceFile(t, root, "app/mod.kg", "Module { name: \"example.com/app\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\nRequire { name: \"example.com/lib\", version: \"v0.1.0\" }\n")
	workspaceFile(t, root, "lib/mod.kg", "Module { name: \"example.com/lib\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n")
	workspaceFile(t, root, "app/main.kg", "import {value} from example.com/lib\nlet n: Int = value()\nprint \"${n}\"\n")
	workspaceFile(t, root, "lib/lib.kg", "pub fn value() -> Int { 42 }\n")
	workspaceFile(t, root, "app/mod.lock.kg", "broken member lock\n")
	workspaceLock(t, root, nil, true)
	std, _ := filepath.Abs("../../../std")
	compiler := internalTestCompiler()
	compiler.CacheDir = t.TempDir()
	s := New(std).WithPackageCache(t.TempDir(), compiler).WithDebounce(0)
	r := &workspaceRecorder{diagnostics: map[uri.URI][]protocol.Diagnostic{}}
	ctx := protocol.WithClient(context.Background(), r)
	params := &protocol.InitializeParams{}
	params.WorkspaceFolders = protocol.NewNullable([]protocol.WorkspaceFolder{{URI: uri.File(root), Name: "root"}})
	params.InitializationOptions, _ = json.Marshal(map[string]any{"workspaceFile": "workspace.kg", "noLocal": true})
	if _, err := s.Initialize(ctx, params); err != nil {
		t.Fatal(err)
	}
	return root, s, ctx, r
}

func workspaceLock(t *testing.T, root string, overlay map[string][]byte, save bool) []byte {
	t.Helper()
	c, err := workspace.ReadOverlay(filepath.Join(root, "workspace.kg"), workspace.Options{NoLocal: true}, overlay)
	if err != nil {
		t.Fatal(err)
	}
	state := module.EmptyLockState(module.LockKindWorkspace)
	state.Inputs = c.Inputs
	data, err := module.EncodeLock(state)
	if err != nil {
		t.Fatal(err)
	}
	if save {
		if err := os.WriteFile(c.LockPath, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return data
}

func openWorkspaceDocument(t *testing.T, s *Server, ctx context.Context, path, text string) {
	t.Helper()
	if err := s.DidOpen(ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{URI: uri.File(path), Version: 1, Text: text}}); err != nil {
		t.Fatal(err)
	}
}

func workspaceSnapshot(t *testing.T, s *Server, ctx context.Context, root string) *snapshot {
	t.Helper()
	snap := s.loadDocFresh(ctx, uri.File(filepath.Join(root, "app/main.kg")))
	if snap.mod == nil || snap.res == nil || snap.err != nil {
		t.Fatalf("workspace load: %v", snap.err)
	}
	return snap
}
