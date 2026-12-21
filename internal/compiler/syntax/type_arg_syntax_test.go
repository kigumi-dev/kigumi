package syntax_test

import (
	"testing"
)

func TestTypeArgSyntaxParses(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, src string }{
		{"result suffix", "fn f() { let x = same[Int!]() }\n"},
		{"array result suffix", "fn f() { let x = same[Array[Int!]]() }\n"},
		{"array literal result", "fn f() { let x = same[[Int!; 2]]() }\n"},
		{"tuple result", "fn f() { let x = same[(Int!, Int)]() }\n"},
		{"unsafe fn type", "fn f() { let x = same[unsafe fn() -> Int]() }\n"},
		{"nested unsafe fn tuple", "fn f() { let x = same[(unsafe fn() -> Int, Int)]() }\n"},
		{"pointer in tuple", "fn f() { let x = same[(*const u8, Int)]() }\n"},
		{"try index preserved", "fn f(xs: Array[Int], i: Int!) { let v = xs[i?] }\n"},
		{"unsafe block index", "fn f(xs: Array[Int], i: Int) { let v = xs[unsafe { i }] }\n"},
		{"option arg", "fn f() { let x = same[Int?]() }\n"},
		{"array type arg", "fn f() { let x = same[[Int; 2]]() }\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parseOK(t, tc.src)
		})
	}
}
