package syntax_test

import (
	"strings"
	"testing"

	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/token"
)

func TestRecordExpressionShorthandHelpCases(t *testing.T) {
	for _, tc := range []struct {
		name, expr string
	}{
		{"mixed_newline", "Point { x\ny: 1 }"},
		{"record_spread", "Point { x, ..other }"},
		{"branch_record", "if true { Point { x } }"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "fn value() { " + tc.expr + " }\nfn after() {}\n"
			tree := syntax.Parse(token.NewFile("fields.kg", []byte(src)))
			if len(tree.Diags) != 1 {
				t.Fatalf("diagnostics = %v, want 1", diagMessages(tree))
			}
			if d := tree.Diags[0]; len(d.Help) != 1 || !strings.Contains(d.Help[0], "`x: x`") {
				t.Fatalf("missing field help: %+v", d)
			}
			decls := tree.List(tree.Root)
			if decls.Len() != 2 || decls.At(1).AsFnDecl().Name().Text() != "after" {
				t.Fatalf("lost following declaration:\n%s", tree.Dump())
			}
		})
	}
}
