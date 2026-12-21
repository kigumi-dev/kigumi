package sem_test

import (
	"testing"

	"kigumi/internal/compiler/printer"
	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/token"
)

func TestFormatPreservesShadowedVoidReturn(t *testing.T) {
	const src = "fn identity[Void](x: Void) -> Void {\n    x\n}\nfn use() -> Int {\n    identity(7)\n}\n"
	tree := syntax.Parse(token.NewFile("main/main.kg", []byte(src)))
	if tree.HasErrors() {
		t.Fatalf("parse errors:\n%s", tree.Dump())
	}
	out := printer.Print(tree)
	reparsed := syntax.Parse(token.NewFile("main/main.kg", []byte(out)))
	if reparsed.HasErrors() {
		t.Fatalf("formatted output does not parse:\n%s", out)
	}
	if twice := printer.Print(reparsed); twice != out {
		t.Fatalf("format is not idempotent:\n--- once ---\n%s--- twice ---\n%s", out, twice)
	}
	if res := checkArgon(t, out); res.HasErrors() {
		t.Fatalf("formatted output does not check:\n%s\n%s", out, res.Render())
	}
}
