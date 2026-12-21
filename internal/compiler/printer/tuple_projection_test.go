package printer_test

import (
	"testing"

	"kigumi/internal/compiler/printer"
	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/token"
)

func TestTupleProjectionFormatting(t *testing.T) {
	for _, src := range []string{
		"let a = p.0 + p._0 + p.1\n",
		"let b = p.1.0\n",
		"let c = p?.0\n",
		"let d = \"x${p.0}y\"\n",
		"type P = {\n    _0 Int\n    x Int\n}\n\nlet e = p._0 + p.x\n",
	} {
		t.Run(src, func(t *testing.T) {
			tree := syntax.Parse(token.NewFile("tuple.kg", []byte(src)))
			if tree.HasErrors() {
				t.Fatalf("input did not parse: %v", tree.Diags)
			}
			once := printer.Print(tree)
			if once != src {
				t.Fatalf("formatter changed tuple projection spelling:\n%s\nwant:\n%s", once, src)
			}
			reparsed := syntax.Parse(token.NewFile("formatted.kg", []byte(once)))
			if reparsed.HasErrors() {
				t.Fatalf("formatted source did not parse: %v", reparsed.Diags)
			}
			if twice := printer.Print(reparsed); twice != once {
				t.Fatalf("formatting is not idempotent:\n%s", twice)
			}
		})
	}
}

func TestTupleProjectionFormattingRoundTrip(t *testing.T) {
	for _, src := range []string{
		"let a = p./* keep */0\n",
		"let a = p\n    .0\n",
		"let a = p?.1.0\n",
	} {
		t.Run(src, func(t *testing.T) {
			tree := syntax.Parse(token.NewFile("tuple.kg", []byte(src)))
			if tree.HasErrors() {
				t.Fatalf("input did not parse: %v", tree.Diags)
			}
			once := printer.Print(tree)
			reparsed := syntax.Parse(token.NewFile("formatted.kg", []byte(once)))
			if reparsed.HasErrors() {
				t.Fatalf("formatted source did not parse: %v\n%s", reparsed.Diags, once)
			}
			if twice := printer.Print(reparsed); twice != once {
				t.Fatalf("formatting is not idempotent:\n%s\nwant:\n%s", twice, once)
			}
		})
	}
}
