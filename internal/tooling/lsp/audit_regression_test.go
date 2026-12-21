package lsp

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"
)

func TestPrepareRenameCrossFileUse(t *testing.T) {
	for _, padded := range []bool{false, true} {
		t.Run(fmt.Sprint(padded), func(t *testing.T) {
			lib := ""
			if padded {
				for i := range 30 {
					lib += fmt.Sprintf("const PAD%d = %d\n", i, i)
				}
			}
			lib += "pub fn value() -> Int { 1 }\n"
			app := "import {value} from app/lib\nprint \"${value()}\"\n"
			root := writeModule(t, map[string]string{
				"mod.kg":          "Module { name: \"app\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n",
				"lib/lib.kg":      lib,
				"cmd/app/main.kg": app,
			})
			s, ctx, _ := startServer(t, root, 0)
			appURI := uri.File(filepath.Join(root, "cmd", "app", "main.kg"))
			openDoc(s, ctx, appURI, 1, app)
			defer func() {
				if recovered := recover(); recovered != nil {
					t.Errorf("prepareRename panicked for valid cross-file use: %v", recovered)
				}
			}()
			prepared, err := s.PrepareRename(ctx, &protocol.PrepareRenameParams{TextDocumentPositionParams: at(appURI, pos(t, app, "value()", 0, 0))})
			if err != nil || prepared == nil {
				t.Fatalf("prepareRename failed: %v %+v", err, prepared)
			}
		})
	}
}

func TestCodeActionParentKindIncludesOrganizeImports(t *testing.T) {
	source := "import text from std/text\nprint \"keep\"\n"
	root := writeModule(t, map[string]string{"main.kg": source})
	s, ctx, _ := startServer(t, root, 0)
	doc := uri.File(filepath.Join(root, "main.kg"))
	openDoc(s, ctx, doc, 1, source)
	for _, kind := range []protocol.CodeActionKind{protocol.CodeActionKindSourceOrganizeImports, protocol.CodeActionKindSource} {
		actions, err := s.CodeAction(ctx, &protocol.CodeActionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: doc},
			Context:      protocol.CodeActionContext{Only: []protocol.CodeActionKind{kind}},
		})
		if err != nil || len(actions) != 1 {
			t.Errorf("kind %q lost organizeImports: %v %+v", kind, err, actions)
		}
	}
}

func TestOrganizeImportsKeepsInlineStatement(t *testing.T) {
	for _, tc := range []struct{ name, source string }{
		{"separate", "import text from std/text\nprint(\"keep\")\n"},
		{"inline", "import text from std/text ; print(\"keep\")\n"},
		{"selected_inline", "import {parseInt} from std/text ; print(\"keep\")\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := writeModule(t, map[string]string{"main.kg": tc.source})
			s, ctx, _ := startServer(t, root, 0)
			doc := uri.File(filepath.Join(root, "main.kg"))
			openDoc(s, ctx, doc, 1, tc.source)
			s.mu.Lock()
			snap := s.loadDocFresh(ctx, doc)
			s.mu.Unlock()
			if snap.res == nil || snap.res.HasErrors() {
				t.Fatalf("invalid original source: %s", snap.res.Render())
			}
			actions, err := s.CodeAction(ctx, &protocol.CodeActionParams{
				TextDocument: protocol.TextDocumentIdentifier{URI: doc},
				Context:      protocol.CodeActionContext{Only: []protocol.CodeActionKind{protocol.CodeActionKindSourceOrganizeImports}},
			})
			if err != nil || len(actions) != 1 {
				t.Fatalf("organize actions: %v %+v", err, actions)
			}
			action := actions[0].(*protocol.CodeAction)
			got := applyEdits(t, tc.source, action.Edit.Changes[doc])
			if !strings.Contains(got, `print("keep")`) {
				t.Fatalf("organize deleted executable code: %q", got)
			}
		})
	}
}

func TestRenameQualifiedTypeKeepsQualifier(t *testing.T) {
	for _, qualified := range []bool{false, true} {
		name := "selected"
		app := "import {Point} from app/lib\nfn read(p: Point) -> Int { p.value }\nprint \"${read(Point { value: 1 })}\"\n"
		if qualified {
			name = "qualified"
			app = "import lib from app/lib\nfn read(p: lib.Point) -> Int { p.value }\nprint \"${read(lib.Point { value: 1 })}\"\n"
		}
		t.Run(name, func(t *testing.T) {
			lib := "pub type Point = { pub value Int }\n"
			root := writeModule(t, map[string]string{
				"mod.kg":          "Module { name: \"app\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n",
				"lib/lib.kg":      lib,
				"cmd/app/main.kg": app,
			})
			s, ctx, _ := startServer(t, root, 0)
			libURI := uri.File(filepath.Join(root, "lib", "lib.kg"))
			appURI := uri.File(filepath.Join(root, "cmd", "app", "main.kg"))
			openDoc(s, ctx, appURI, 1, app)
			s.mu.Lock()
			snap := s.loadDocFresh(ctx, appURI)
			s.mu.Unlock()
			if snap.res == nil || snap.res.HasErrors() {
				t.Fatalf("invalid original source: %s", snap.res.Render())
			}
			edit, err := s.Rename(ctx, &protocol.RenameParams{TextDocumentPositionParams: at(libURI, pos(t, lib, "Point", 0, 0)), NewName: "Spot"})
			if err != nil || edit == nil {
				t.Fatalf("valid type rename rejected: %v %+v", err, edit)
			}
			got := applyEdits(t, app, edit.Changes[appURI])
			want := strings.ReplaceAll(app, "Point", "Spot")
			if got != want {
				t.Fatalf("rename changed qualifiers: %q want %q", got, want)
			}
		})
	}
}
