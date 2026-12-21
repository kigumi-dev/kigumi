package sem_test

import (
	"testing"

	"kigumi/internal/compiler/printer"
	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/token"
)

func TestFormatPreservesParenConstTypeArgs(t *testing.T) {
	const src = "type Pack[const N: usize] = { pub n usize }\ntype Flag[const B: Bool] = { pub b Bool }\nfn takePack(p: Pack[(3)]) -> usize {\n    p.n\n}\nfn takeFlag(f: Flag[(true)]) -> Bool {\n    f.b\n}\nfn sizes(a: [Int; (3)]) -> usize {\n    a.len()\n}\n"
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
