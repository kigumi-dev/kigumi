package sem_test

import (
	"strings"
	"testing"
)

func TestMissingMethodFreeAPIGuidance(t *testing.T) {
	for _, tc := range []struct{ name, src, call, importLine string }{
		{"to_int", `fn f(s: String) { _ = s.toInt() }`, "text.parseInt(value)", "import text from std/text"},
		{"associated_parse", `fn f(s: String) { _ = Int.parse(s) }`, "text.parseInt(value)", "import text from std/text"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := checkArgon(t, tc.src).Render()
			if strings.Count(out, "error[") != 1 || !strings.Contains(out, "error[E510]") || !strings.Contains(out, tc.call) || tc.importLine != "" && !strings.Contains(out, tc.importLine) {
				t.Fatalf("missing applicable free API/import:\n%s", out)
			}
			if strings.Contains(out, "did you mean") {
				t.Fatalf("free API guidance must not conflict with a spelling replacement:\n%s", out)
			}
		})
	}
}

func TestMissingMethodDoesNotSuggestInapplicableFreeAPI(t *testing.T) {
	for _, src := range []string{
		`fn f(xs: &Array[Int]) { _ = xs.join(",") }`,
		`fn f(x: f32) { _ = x.min(1.0) }`,
		`fn f(x: u128) { _ = x.abs() }`,
		`fn f(x: usize) { _ = x.abs() }`,
		`type R = { pub n Int }; fn f(r: R) { _ = r.abs() }`,
	} {
		out := checkArgon(t, src).Render()
		if !strings.Contains(out, "error[E510]") || strings.Contains(out, "use the free function") || strings.Contains(out, "sortedBy") {
			t.Errorf("inapplicable advice for %q:\n%s", src, out)
		}
	}
}

func TestFreeAPIGuidanceKeepsDeclaredMethods(t *testing.T) {
	res := checkArgon(t, `type R = { pub n Int }
fn R.abs(self) -> Int { self.n }
fn f(r: R) -> Int { r.abs() }
`)
	if res.HasErrors() {
		t.Fatal(res.Render())
	}
}

func TestFreeAPIGuidanceExamplesCheck(t *testing.T) {
	res := checkArgon(t, `import text from std/text
import array from std/array
import math from std/math
fn f(value: String, old: String, new: String, items: &Array[String], separator: String, n: Int, other: Int) {
    _ = text.parseInt(value)
    _ = text.replace(value, old, new)
    _ = text.tryReplace(value, old, new)
    _ = array.join(items, separator)
    _ = array.tryJoin(items, separator)
    _ = math.abs(n)
    _ = math.min(n, other)
    _ = math.max(n, other)
}
fn owned(items: Array[String]) { _ = array.join(&items, ",") }
`)
	if res.HasErrors() {
		t.Fatal(res.Render())
	}
}

func TestNumericFreeAPIGuidanceExamplesCheck(t *testing.T) {
	var src strings.Builder
	src.WriteString("import math from std/math\n")
	for _, typ := range []string{"i8", "i16", "i32", "Int", "i128", "isize", "u8", "u16", "u32", "u64", "f32", "Float"} {
		src.WriteString("fn abs" + typ + "(x: " + typ + ") { _ = math.abs(x) }\n")
	}
	for _, typ := range []string{"i8", "i16", "i32", "Int", "isize", "u8", "u16", "u32", "u64", "usize", "Float"} {
		src.WriteString("fn bounds" + typ + "(x: " + typ + ", y: " + typ + ") { _ = math.min(x, y); _ = math.max(x, y) }\n")
	}
	if res := checkArgon(t, src.String()); res.HasErrors() {
		t.Fatal(res.Render())
	}
}
