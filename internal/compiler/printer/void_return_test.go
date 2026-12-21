package printer_test

import (
	"testing"

	"kigumi/internal/compiler/printer"
	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/diag"
	"kigumi/internal/lang/token"
)

func formatVoidReturnOK(t *testing.T, src string) string {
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

func TestFormatterKeepsShadowedVoidReturns(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, src, want string
	}{
		{"fn generic Void", "fn identity[Void](x: Void) -> Void {\n    x\n}\n", "fn identity[Void](x: Void) -> Void {\n    x\n}\n"},
		{"method receiver Void", "fn Box[Void].get(self) -> Void {\n    self\n}\n", "fn Box[Void].get(self) -> Void {\n    self\n}\n"},
		{"interface generic Void", "interface Holder[Void] {\n    fn get(self) -> Void\n}\n", "interface Holder[Void] {\n    fn get(self) -> Void\n}\n"},
		{"builtin Void omitted", "fn cleanup() -> Void {}\n", "fn cleanup() {}\n"},
		{"other generic keeps omission", "fn cleanup[T](x: T) -> Void {}\n", "fn cleanup[T](x: T) {}\n"},
		{"builtin Void in generic interface", "interface Closer[T] {\n    fn close(self) -> Void\n}\n", "interface Closer[T] {\n    fn close(self)\n}\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := formatVoidReturnOK(t, tc.src); got != tc.want {
				t.Fatalf("unexpected formatting:\n--- got ---\n%s--- want ---\n%s", got, tc.want)
			}
		})
	}
}
