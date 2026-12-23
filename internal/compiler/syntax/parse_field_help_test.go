package syntax_test

import (
	"strings"
	"testing"

	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/token"
)

func TestFieldSyntaxHelp(t *testing.T) {
	for _, tc := range []struct {
		name, expr, help string
		count            int
	}{
		{"record", "Point { x, y }", "field value explicitly", 2},
		{"record_newline", "Point { x\ny }", "field value explicitly", 2},
		{"mixed_record", "Point { x, y: 1 }", "`x: x`", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "fn value() { " + tc.expr + " }\nfn after() {}\n"
			tree := syntax.Parse(token.NewFile("fields.kg", []byte(src)))
			if !tree.HasErrors() || len(tree.Diags) != tc.count {
				t.Fatalf("diagnostics = %v, want %d", diagMessages(tree), tc.count)
			}
			for _, d := range tree.Diags {
				if len(d.Help) != 1 || !strings.Contains(d.Help[0], tc.help) {
					t.Fatalf("missing help: %+v", d)
				}
			}
			decls := tree.List(tree.Root)
			if decls.Len() != 2 || decls.At(1).AsFnDecl().Name().Text() != "after" {
				t.Fatalf("lost following declaration:\n%s", tree.Dump())
			}
		})
	}
}

func TestFieldSyntaxHelpKeepsIndependentErrors(t *testing.T) {
	src := "fn value() { Point { x } }\nfn after() { let value = }\n"
	tree := syntax.Parse(token.NewFile("fields.kg", []byte(src)))
	for _, d := range tree.Diags {
		if int(d.Loc.Span.Start) > strings.Index(src, "fn after") {
			return
		}
	}
	t.Fatal("lost the independent error")
}

func TestExplicitFieldSyntaxStillParses(t *testing.T) {
	parseOK(t, "fn value() { Point { x: pair._0, y: pair._1 } }\n")
	parseOK(t, "fn value(p: Point) { let Point { x, y } = p }\n")
}

func TestPubInPathIsASyntaxError(t *testing.T) {
	tree := syntax.Parse(token.NewFile("vis.kg", []byte("pub(in app.core) fn helper() {}\nfn after() {}\n")))
	if !tree.HasErrors() || len(tree.Diags) == 0 || !strings.Contains(strings.Join(tree.Diags[0].Help, " "), "pub(module)") {
		t.Fatalf("diagnostics = %v", diagMessages(tree))
	}
}
