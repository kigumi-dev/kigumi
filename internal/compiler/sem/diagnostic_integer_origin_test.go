package sem_test

import (
	"strings"
	"testing"
)

func TestIntegerLiteralOriginGuidance(t *testing.T) {
	for _, tc := range []struct {
		name, body, code, declaration, inferred string
	}{
		{"mutable_comparison", "let mut i = 0; let _: Int = i; _ = i < xs.len()", "E405", "let mut i: usize = 0", "Int"},
		{"immutable_index", "let i = (0); let _: u8 = i; _ = xs[i]", "E615", "let i: usize = 0", "u8"},
		{"reverse_comparison", "let i = 1; let _: Int = i; _ = xs.len() > i", "E405", "let i: usize = 1", "Int"},
		{"arithmetic", "let i = 1; let _: Int = i; _ = i + xs.len()", "E405", "let i: usize = 1", "Int"},
		{"compound", "let mut i = 0; let _: Int = i; i += xs.len()", "E405", "let mut i: usize = 0", "Int"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := checkArgon(t, "fn f(xs: &Array[Int]) { "+tc.body+" }")
			out := res.Render()
			for _, want := range []string{"error[" + tc.code + "]", "was inferred as `" + tc.inferred + "`", tc.declaration} {
				if !strings.Contains(out, want) {
					t.Errorf("missing %q:\n%s", want, out)
				}
			}
			for _, f := range res.Files {
				for _, d := range f.Diags {
					if d.Code == tc.code && (len(d.Notes) != 1 || len(d.Fixes) != 0) {
						t.Errorf("want origin note without an automatic type edit: %#v", d)
					}
				}
			}
		})
	}
}

func TestIntegerOriginKeepsCheckedConversion(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"parameter", "_ = xs[i]"},
		{"annotation", "let j: Int = 0; _ = xs[j]"},
		{"call", "let j = get(); _ = xs[j]"},
		{"expression", "let j = 1 + 2; _ = xs[j]"},
		{"alias", "let j = i; _ = xs[j]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := checkArgon(t, "fn get() -> Int { 0 }\nfn f(xs: &Array[Int], i: Int) { "+tc.body+" }").Render()
			if !strings.Contains(out, "error[E615]") || !strings.Contains(out, ".toUsize()") || strings.Contains(out, "was inferred") || strings.Contains(out, "annotate its declaration") {
				t.Fatalf("expected only checked conversion guidance:\n%s", out)
			}
		})
	}
	neg := checkArgon(t, "fn f(xs: &Array[Int]) { let j = -1; _ = xs[j] }")
	if out := neg.Render(); !strings.Contains(out, "error[E402]") || strings.Contains(out, ".toUsize()") || strings.Contains(out, "was inferred") {
		t.Fatalf("negative literal into usize must report the literal range, not a conversion:\n%s", out)
	}
	out := checkArgon(t, "fn f(xs: &Array[Int], n: Int) { let mut i = 0; i = n; _ = xs[i] }").Render()
	if !strings.Contains(out, "if assigned values may be negative") || !strings.Contains(out, ".toUsize()") {
		t.Fatalf("mutable values still need checked conversion guidance:\n%s", out)
	}
}

func TestIntegerOriginSuggestedAnnotationsCheck(t *testing.T) {
	res := checkArgon(t, "fn f(xs: &Array[Int]) { let mut i: usize = 0; for i < xs.len() { _ = xs[i]; i += 1 } }")
	if res.HasErrors() {
		t.Fatal(res.Render())
	}
}
