package syntax_test

import (
	"strings"
	"testing"

	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/token"
)

func TestESCEscapeHelp(t *testing.T) {
	for _, literal := range []string{`"\e[0m"`, `'\e'`} {
		t.Run(literal, func(t *testing.T) {
			tree := syntax.Parse(token.NewFile("esc.kg", []byte("let s = "+literal+"\nfn after() {}\n")))
			if len(tree.Diags) != 1 {
				t.Fatalf("diagnostics = %v, want 1", diagMessages(tree))
			}
			d := tree.Diags[0]
			if !strings.Contains(d.Msg, "invalid escape sequence") || len(d.Help) != 1 || !strings.Contains(d.Help[0], `\u{1b}`) {
				t.Fatalf("unexpected diagnostic: %+v", d)
			}
			decls := tree.List(tree.Root)
			if decls.Len() != 2 || decls.At(1).AsFnDecl().Name().Text() != "after" {
				t.Fatalf("lost the following declaration:\n%s", tree.Dump())
			}
		})
	}
	tree := syntax.Parse(token.NewFile("esc.kg", []byte(`let s = "\q"`+"\n")))
	if len(tree.Diags) != 1 || len(tree.Diags[0].Help) != 0 {
		t.Fatalf("unknown escape must not suggest ESC: %+v", tree.Diags)
	}
}

func TestRawStringPrefixAndEscapeDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		count     int
	}{
		{"escaped_prefix", `let a = r"a\\b"` + "\nfn after() {}\n", 1},
		{"bad_escape", `let a = r"a\b"` + "\n", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tree := syntax.Parse(token.NewFile("raw.kg", []byte(tc.src)))
			if len(tree.Diags) != tc.count {
				t.Fatalf("diagnostics = %v, want %d", diagMessages(tree), tc.count)
			}
			raw, escape := 0, 0
			for _, d := range tree.Diags {
				switch {
				case strings.Contains(d.Msg, "raw string literals are not supported"):
					raw++
					if len(d.Help) != 1 || !strings.Contains(d.Help[0], `\\`) {
						t.Fatalf("raw prefix diagnostic lacks backslash help: %+v", d)
					}
				case strings.Contains(d.Msg, "invalid escape sequence"):
					escape++
					if len(d.Help) != 0 {
						t.Fatalf("unknown escape must not suggest ESC: %+v", d)
					}
				default:
					t.Fatalf("unexpected diagnostic: %+v", d)
				}
			}
			if raw != 1 || escape != tc.count-1 {
				t.Fatalf("raw=%d escape=%d in %+v", raw, escape, tree.Diags)
			}
			if tc.name == "escaped_prefix" {
				decls := tree.List(tree.Root)
				if decls.Len() != 2 || decls.At(1).AsFnDecl().Name().Text() != "after" {
					t.Fatalf("lost the following declaration:\n%s", tree.Dump())
				}
			}
		})
	}
}
