package syntax_test

import (
	"strings"
	"testing"
	"time"

	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/token"
)

// FuzzParse checks the resilience contract only: any input yields a tree and
// diagnostics without panicking, and every node span lies inside the source.
func FuzzParse(f *testing.F) {
	for _, seed := range []string{
		"let x = 1\n", "fn f(a: Int) -> Int { a + 1 }\n", "type S = A(x: Int) | B\n",
		"let p = $\"cat ${path} | grep E > out 2>&1\"\n", "print \"x=${1 + 2}\"\n",
		"match x { Some(v) -> v, None -> 0 }\n",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, src string) {
		start := time.Now()
		tree := syntax.Parse(token.NewFile("fuzz", []byte(src)))
		if d := time.Since(start); d > 2*time.Second {
			t.Fatalf("parser took %s on %q", d, src)
		}
		for n := range tree.All() {
			sp := n.Span()
			if int(sp.End) > len(src) || sp.Start > sp.End {
				t.Fatalf("node %d span %v out of range", n.ID(), sp)
			}
		}
	})
}

func TestParseUnclosedNestingIsLinear(t *testing.T) {
	for name, src := range map[string]string{
		"parens":   "!" + strings.Repeat("(", 9000),
		"brackets": strings.Repeat("[", 9000),
		"mixed":    strings.Repeat("([{", 3000),
	} {
		start := time.Now()
		syntax.Parse(token.NewFile(name, []byte(src)))
		if d := time.Since(start); d > time.Second {
			t.Errorf("%s: parse took %s", name, d)
		}
	}
}

func TestUnclosedNoteSurvivesInterpolation(t *testing.T) {
	tree := syntax.Parse(token.NewFile("x", []byte(`foo("${(}")(`)))
	found := false
	for _, d := range tree.Diags {
		for _, n := range d.Notes {
			if strings.Contains(n.Msg, "is opened here") {
				found = true
				if n.Loc.Span.Start != 11 || n.Loc.Span.End != 12 {
					t.Errorf("note points at %v, want the `(` at 11..12", n.Loc.Span)
				}
			}
		}
	}
	if !found {
		t.Error("no unclosed-bracket note")
	}
}
