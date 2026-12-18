package lsp_test

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"
)

func TestNativePackageManifestDiagnostics(t *testing.T) {
	for _, tc := range []struct{ pkg, want string }{{"main", ""}, {"missing", "package directory"}, {"../outside", "package directory relative"}} {
		t.Run(tc.pkg, func(t *testing.T) {
			root := manifestRoot(t)
			s, ctx, rec := manifestServer(t, root)
			doc := uri.File(filepath.Join(root, "mod.kg"))
			text := validManifest + `Source { c: "inactive.c", package: "` + tc.pkg + `" }` + "\n"
			if err := s.DidOpen(ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{URI: doc, Version: 1, Text: text}}); err != nil {
				t.Fatal(err)
			}
			last := lastDiagnostics(rec, doc)
			if last == nil {
				t.Fatal("no manifest diagnostics")
			}
			if tc.want == "" {
				if len(last.Diagnostics) != 0 {
					t.Fatalf("valid package: %+v", last.Diagnostics)
				}
			} else {
				found := false
				for _, d := range last.Diagnostics {
					found = found || strings.Contains(fmt.Sprint(d.Message), tc.want)
				}
				if !found {
					t.Fatalf("missing %q: %+v", tc.want, last.Diagnostics)
				}
			}
		})
	}
}
