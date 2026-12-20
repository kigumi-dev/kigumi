package lsp_test

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"
)

func TestWorkspaceManifestDiagnostics(t *testing.T) {
	for _, tc := range []struct{ text, want string }{
		{"Workspace { format: \"1\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\nMember { path: \".\" }\n", ""},
		{"Workspace { format: \"1\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\nMember { path: \"missing\" }\n", "missing"},
		{"Workspace { format: \"1\", default: \".\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\nMember { path: \".\" }\n", "default"},
		{"Workspace { format: \"1\" }\nMember { path: \".\" }\n", "needs a Toolchain record"},
		{"fn ordinarySource() {}\n", "rename ordinary source"},
	} {
		root := manifestRoot(t)
		s, ctx, rec := manifestServer(t, root)
		doc := uri.File(filepath.Join(root, "workspace.kg"))
		if err := s.DidOpen(ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{URI: doc, Version: 1, Text: tc.text}}); err != nil {
			t.Fatal(err)
		}
		last := lastDiagnostics(rec, doc)
		if last == nil {
			t.Fatal("workspace diagnostics absent")
		}
		if tc.want == "" {
			if len(last.Diagnostics) != 0 {
				t.Fatalf("valid workspace: %+v", last.Diagnostics)
			}
		} else if !strings.Contains(fmt.Sprint(last.Diagnostics), tc.want) {
			t.Fatalf("want %q: %+v", tc.want, last.Diagnostics)
		}
	}
}
