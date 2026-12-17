package sem_test

import (
	"strings"
	"testing"
)

// The retired name of `[T; N]` is not an alias: it stays undefined, with a help naming the bracket form.
func TestLegacyArrayNameGetsTheBracketHelp(t *testing.T) {
	t.Parallel()
	cases := []struct{ src, help string }{
		{"fn f(a: FixedArray[u8, 4]) -> usize { a.len() }\n", "the fixed-size array type is written `[u8; 4]`"},
		{"fn f(a: FixedArray[Thing[u8], N]) {}\n", "the fixed-size array type is written `[T; N]`"},
		{"fn f() {\n    let a = FixedArray.filled[u8, 4](0)\n}\n", "build one with `[value; N]` or `[a, b, c]`"},
	}
	for _, c := range cases {
		res := checkPoolCount(t, c.src)
		out := res.Render()
		if !strings.Contains(out, "error[E100]: undefined name `FixedArray`") || !strings.Contains(out, c.help) {
			t.Errorf("%q:\n%s", c.src, out)
		}
	}
}
