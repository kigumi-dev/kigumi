package syntax_test

import (
	"strings"
	"testing"

	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/token"
)

func TestMatchFatArrowRecovery(t *testing.T) {
	for _, tc := range []struct {
		name string
		arms string
		want int
	}{
		{"one", "Some(v) => v\nNone -> 0", 1},
		{"two", "Some(v) => v\nNone => 0", 2},
		{"guard", "Some(v) if v > 0 => v, _ -> 0", 1},
		{"comment", "Some(v) => // value\nv\nNone -> 0", 1},
		{"nested", "Some(v) -> match v { 0 => 1, _ -> 2 }\nNone -> 0", 1},
		{"lambda", "Some(v) => (x) => x\nNone -> (x) => 0", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "fn f(x: Int?) { match x {\n" + tc.arms + "\n} }\nfn after() {}\n"
			tree := syntax.Parse(token.NewFile("match.kg", []byte(src)))
			if !tree.HasErrors() || len(tree.Diags) != tc.want {
				t.Fatalf("diagnostics = %v, want %d errors", diagMessages(tree), tc.want)
			}
			for _, d := range tree.Diags {
				if d.Code != syntax.ErrorCode || d.Msg != "expected ->, found =>" || len(d.Help) != 1 || !strings.Contains(d.Help[0], "Some(v) -> v") {
					t.Fatalf("unexpected diagnostic: %+v", d)
				}
				if got := string(tree.File.Src[d.Loc.Span.Start:d.Loc.Span.End]); got != "=>" {
					t.Fatalf("diagnostic covers %q, want =>", got)
				}
			}
			decls := tree.List(tree.Root)
			if decls.Len() != 2 || decls.At(1).AsFnDecl().Name().Text() != "after" {
				t.Fatalf("lost following declaration:\n%s", tree.Dump())
			}
			if got := decls.At(0).AsFnDecl().Body().Tail().AsMatch().Arms().Len(); got != 2 {
				t.Fatalf("parsed %d arms, want 2", got)
			}
		})
	}
}

func TestMatchFatArrowKeepsFollowingError(t *testing.T) {
	src := "fn f(x: Int) { match x { _ => 1 } }\nfn after() { let n = }\n"
	tree := syntax.Parse(token.NewFile("match.kg", []byte(src)))
	for _, d := range tree.Diags {
		if int(d.Loc.Span.Start) > strings.Index(src, "fn after") && d.Msg != "expected ->, found =>" {
			return
		}
	}
	t.Fatalf("lost the independent error: %v", diagMessages(tree))
}

func TestMatchArrowAllowsLambdaBody(t *testing.T) {
	tree := parseOK(t, "fn f(x: Int) { match x { 0 -> (v) => v, _ -> (v) => 0 } }\n")
	arms := tree.List(tree.Root).At(0).AsFnDecl().Body().Tail().AsMatch().Arms()
	for arm := range arms.Views() {
		if arm.AsArm().Body().Kind() != syntax.Lambda {
			t.Fatalf("lambda body changed:\n%s", tree.Dump())
		}
	}
}
