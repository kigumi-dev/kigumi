package syntax_test

import (
	"strings"
	"testing"

	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/token"
)

func TestRetiredNoallocModifierIsNamed(t *testing.T) {
	t.Parallel()
	for _, src := range []string{
		"noalloc fn f() {}\n",
		"pub pure noalloc fn f() {}\n",
		"fn g(f: noalloc fn() -> Int) -> Int { f() }\n",
	} {
		tree := syntax.Parse(token.NewFile("main.kg", []byte(src)))
		found := false
		for _, d := range tree.Diags {
			found = found || strings.Contains(d.Msg, "`noalloc` is no longer a modifier")
		}
		if !found {
			t.Errorf("%q: want the retired modifier named, got %+v", src, tree.Diags)
		}
	}
}
