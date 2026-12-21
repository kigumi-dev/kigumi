package syntax_test

import (
	"strings"
	"testing"

	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/diag"
	"kigumi/internal/lang/token"
)

func nestedArraySource(depth int) string {
	return "fn f() {\n    let x = " + strings.Repeat("[", depth) + "1" + strings.Repeat("]", depth) + "\n}\n"
}

func TestNestedArrayLiteralParsesDepth(t *testing.T) {
	t.Parallel()
	for _, depth := range []int{1, 2, 16, 512, 2048} {
		src := nestedArraySource(depth)
		tree := syntax.Parse(token.NewFile("x.kg", []byte(src)))
		for _, d := range tree.Diags {
			if d.Severity == diag.Error {
				t.Fatalf("depth %d: %v", depth, d)
			}
		}
		inner := tree.List(tree.Root).At(0).AsFnDecl().Body().At(0).AsLet().Init().AsCall()
		for level := 1; level < depth; level++ {
			inner = inner.Args().At(0).AsCall()
		}
		if inner.Callee().Kind() != syntax.ArrayCtor || inner.Args().Len() != 1 {
			t.Fatalf("depth %d: innermost node is not a one-element array literal", depth)
		}
		if lit := inner.Args().At(0); lit.Kind() != syntax.IntLit || lit.Tok().Text() != "1" {
			t.Fatalf("depth %d: innermost literal is %v", depth, lit.Kind())
		}
	}
}

func TestNestedArrayRepeatAndListsStillParse(t *testing.T) {
	t.Parallel()
	src := "let a = [[1; 2]; 3]\nlet b = [[1, 2], [3; 4]]\nlet c = [1, (2; 3)]\n"
	tree := syntax.Parse(token.NewFile("x.kg", []byte(src)))
	if len(tree.Diags) == 0 {
		t.Fatal("expected the malformed `(2; 3)` list entry to report a parse error")
	}
	root := tree.List(tree.Root)
	a := root.At(0).AsLet().Init().AsCall()
	if !a.Callee().AsArrayCtor().Len().Valid() || a.Args().At(0).AsCall().Callee().AsArrayCtor().Len().Valid() != true {
		t.Fatal("nested repeat form was not parsed as two repeat literals")
	}
	b := root.At(1).AsLet().Init().AsCall()
	if b.Callee().AsArrayCtor().Len().Valid() {
		t.Fatal("outer list was mistaken for a repeat")
	}
	items := b.Args()
	if items.At(0).AsCall().Callee().AsArrayCtor().Len().Valid() {
		t.Fatal("inner list was mistaken for a repeat")
	}
	if !items.At(1).AsCall().Callee().AsArrayCtor().Len().Valid() {
		t.Fatal("inner repeat inside a list was not detected")
	}
}
