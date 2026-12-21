package printer_test

import (
	"testing"

	"kigumi/internal/compiler/printer"
	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/diag"
	"kigumi/internal/lang/token"
)

func formatConstTypeArgOK(t *testing.T, src string) string {
	t.Helper()
	tree := syntax.Parse(token.NewFile("x.kg", []byte(src)))
	for _, d := range tree.Diags {
		if d.Severity == diag.Error {
			t.Fatalf("parse %q: %v", src, d)
		}
	}
	got := printer.Print(tree)
	reparsed := syntax.Parse(token.NewFile("y.kg", []byte(got)))
	for _, d := range reparsed.Diags {
		if d.Severity == diag.Error {
			t.Fatalf("formatted output does not parse: %v\n%s", d, got)
		}
	}
	if twice := printer.Print(reparsed); twice != got {
		t.Fatalf("format is not idempotent\n--- once ---\n%s--- twice ---\n%s", got, twice)
	}
	return got
}

func TestFormatPreservesParenConstTypeArgs(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, src string }{
		{"array length", "fn f(x: [Int; (3)]) {}\n"},
		{"const type arg", "fn f(x: Pack[(3)]) {}\n"},
		{"bool type arg", "fn f(x: Flag[(true)]) {}\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := formatConstTypeArgOK(t, tc.src); got != tc.src {
				t.Fatalf("formatted output lost the parenthesized literal:\n--- got ---\n%s--- want ---\n%s", got, tc.src)
			}
		})
	}
}
