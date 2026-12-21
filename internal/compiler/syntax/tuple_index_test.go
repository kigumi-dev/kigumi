package syntax_test

import (
	"strings"
	"testing"

	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/token"
)

func TestTupleIndexLexing(t *testing.T) {
	for _, tc := range []struct {
		src, want string
		errs      int
	}{
		{"p.0", "identifier(p) . integer(0)", 0},
		{"p.1.0", "identifier(p) . integer(1) . integer(0)", 0},
		{"p?.0", "identifier(p) ?. integer(0)", 0},
		{"p.0.foo", "identifier(p) . integer(0) . identifier(foo)", 0},
		{"p./* c */0", "identifier(p) . block comment integer(0)", 0},
		{"1.0 2e10", "float(1.0) float(2e10)", 0},
		{"1..2", "integer(1) .. integer(2)", 0},
		{"a...b", "identifier(a) ... identifier(b)", 0},
	} {
		t.Run(tc.src, func(t *testing.T) {
			got, errs := kinds(tc.src)
			if got != tc.want || errs != tc.errs {
				t.Fatalf("Lex(%q) = %q (%d errors), want %q (%d errors)", tc.src, got, errs, tc.want, tc.errs)
			}
		})
	}
}

func TestTupleIndexParsing(t *testing.T) {
	src := `fn value(p: (Int, (Int, Int)), q: Option[(Int, Int)]) {
    let a = p.0
    let b = p.1.0
    let c = p?._0
    let d = p
        .0
    let e = p./* comment */1
    let s = "${p.1.1}"
}
`
	parseOK(t, src)
}

func TestTupleIndexMalformedDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		expr, message string
	}{
		{"p.00", "leading zero"},
		{"p.1_0", "cannot contain `_`"},
		{"p.0x1", "base prefixes"},
		{"p.1e2", "exponent"},
		{"p.1u8", "suffix"},
	} {
		t.Run(tc.expr, func(t *testing.T) {
			src := "fn value(p: (Int, Int)) { " + tc.expr + " }\nfn after() {}\n"
			tree := syntax.Parse(token.NewFile("tuple.kg", []byte(src)))
			if len(tree.Diags) != 1 {
				t.Fatalf("diagnostics = %v, want 1", diagMessages(tree))
			}
			d := tree.Diags[0]
			if !strings.Contains(d.Msg, tc.message) || len(d.Help) != 1 || !strings.Contains(d.Help[0], "pair.0") {
				t.Fatalf("unexpected diagnostic: %+v", d)
			}
			decls := tree.List(tree.Root)
			if decls.Len() != 2 || decls.At(1).AsFnDecl().Name().Text() != "after" {
				t.Fatalf("lost the following declaration:\n%s", tree.Dump())
			}
		})
	}
	for _, expr := range []string{"p.-1", "p.+1"} {
		t.Run(expr, func(t *testing.T) {
			src := "fn value(p: (Int, Int)) { " + expr + " }\n"
			tree := syntax.Parse(token.NewFile("tuple.kg", []byte(src)))
			if !tree.HasErrors() {
				t.Fatalf("%s parsed without errors", expr)
			}
		})
	}
}
