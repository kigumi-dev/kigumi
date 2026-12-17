package sem_test

import (
	"strings"
	"testing"
)

func TestStringConcatOperators(t *testing.T) {
	t.Parallel()
	const src = `type Label = { pub mut text String }

pure fn join(a: String, b: String) -> String { a + b }
pure fn joinBorrowed(a: &String, b: &String) -> String { a + b }
fn append(s: &mut String, tail: String) { *s += tail }
fn update(mut label: Label, mut values: Array[String]) {
    label.text += "!"
    values[0] += "!"
}

const PREFIX: String = "a" + ""
const TEXT: String = PREFIX + "β"
let literal = comptime ("a" + "β")
let mut s = join(TEXT, literal)
s += s
append(&mut s, "!")
let borrowed = joinBorrowed(&s, &literal)
update(Label { text: borrowed }, Array.of("x"))
`
	if got := checkArgon(t, src); got.HasErrors() {
		t.Fatalf("String operators must check:\n%s", got.Render())
	}
}

func TestStringConcatRejectsOtherOperands(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, src, code string }{
		{"integer", `fn f(s: String, n: Int) { _ = s + n }`, "E400"},
		{"character", `fn f(s: String, c: Char) { _ = s + c }`, "E400"},
		{"bytes", `fn f(mut s: String, b: Bytes) { s += b }`, "E400"},
		{"subtract", `fn f(a: String, b: String) { _ = a - b }`, "E600"},
		{"immutable", `fn f(a: String, b: String) { a += b }`, "E701"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if out := checkArgon(t, tc.src).Render(); !strings.Contains(out, "error["+tc.code+"]") {
				t.Fatalf("want %s:\n%s", tc.code, out)
			}
		})
	}
}

func TestStringConcatAllocationProfiles(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, expr string }{
		{"method", `_ = s.concat("b")`},
		{"binary", `_ = s + "b"`},
		{"compound", `s += "b"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "let mut s = \"a\"\n" + tc.expr + "\n"
			if out := checkNoDefault(t, src).Render(); !strings.Contains(out, "needs the default allocator") {
				t.Errorf("concatenation must require an allocator:\n%s", out)
			}
			if out := checkRecoverableOnly(t, src).Render(); !strings.Contains(out, "recoverable-only") {
				t.Errorf("concatenation must preserve allocation failure behavior:\n%s", out)
			}
		})
	}
}
