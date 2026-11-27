package sem_test

import (
	"strings"
	"testing"

	"kigumi/internal/compiler/sem"
	"kigumi/internal/compiler/syntax"
	"kigumi/internal/devkit/semfixture"
	"kigumi/internal/lang/token"
	"kigumi/internal/toolchain/contract/schema"
)

// Simple const evaluation compares Char and Bytes exactly as a runtime
// expression does: Char by scalar value, Bytes by contents. The literals
// cover `!=`, the ends of the Char range, and Char/Bytes consts used as
// operands rather than literals.
func TestConstCharAndBytesComparisons(t *testing.T) {
	t.Parallel()
	src := `const CHAR_EQ: Bool = 'a' == 'a'
const CHAR_NE: Bool = 'a' != 'b'
const CHAR_NE_SAME: Bool = 'a' != 'a'
const CHAR_LT: Bool = 'a' < 'z'
const CHAR_LE: Bool = 'z' <= 'z'
const CHAR_GT: Bool = 'z' > 'a'
const CHAR_GE: Bool = 'a' >= 'z'
const CHAR_MIN_EQ: Bool = '\u{0}' == '\u{0}'
const CHAR_MIN_LT_MAX: Bool = '\u{0}' < '\u{10FFFF}'
const CHAR_MAX_GT_MIN: Bool = '\u{10FFFF}' > '\u{0}'
const CHAR_MAX_LT_MIN: Bool = '\u{10FFFF}' < '\u{0}'
const CHAR_A: Char = 'a'
const CHAR_Z: Char = 'z'
const CHAR_CONST_LT: Bool = CHAR_A < CHAR_Z
const CHAR_CONST_EQ: Bool = CHAR_A == CHAR_A
const BYTES_EQ: Bool = b"abc" == b"abc"
const BYTES_NE: Bool = b"abc" != b"abd"
const BYTES_NE_SAME: Bool = b"abc" != b"abc"
const BYTES_EMPTY: Bool = b"" == b""
const BYTES_EMPTY_NE: Bool = b"" != b"a"
const BYTES_LEN: Bool = b"ab" == b"abc"
const BYTES_NUL: Bool = b"\x00" == b"\x00"
const BYTES_LEFT: Bytes = b"abc"
const BYTES_RIGHT: Bytes = b"abd"
const BYTES_CONST_EQ: Bool = BYTES_LEFT == BYTES_LEFT
const BYTES_CONST_NE: Bool = BYTES_LEFT != BYTES_RIGHT
print "${CHAR_EQ}"
`
	main := &sem.Package{Path: "main"}
	main.Entry = syntax.Parse(token.NewFile("main/main.kg", []byte(src)))
	main.Files = []*syntax.Tree{main.Entry}
	res := sem.CheckWith(&sem.Module{Packages: append(semfixture.LoadStd(t, "../../../std"), main)}, schema.GenerateDerive)
	if res.HasErrors() {
		t.Fatalf("unexpected errors:\n%s", res.Render())
	}
	want := map[string]bool{
		"CHAR_EQ":         true,
		"CHAR_NE":         true,
		"CHAR_NE_SAME":    false,
		"CHAR_LT":         true,
		"CHAR_LE":         true,
		"CHAR_GT":         true,
		"CHAR_GE":         false,
		"CHAR_MIN_EQ":     true,
		"CHAR_MIN_LT_MAX": true,
		"CHAR_MAX_GT_MIN": true,
		"CHAR_MAX_LT_MIN": false,
		"CHAR_CONST_LT":   true,
		"CHAR_CONST_EQ":   true,
		"BYTES_EQ":        true,
		"BYTES_NE":        true,
		"BYTES_NE_SAME":   false,
		"BYTES_EMPTY":     true,
		"BYTES_EMPTY_NE":  true,
		"BYTES_LEN":       false,
		"BYTES_NUL":       true,
		"BYTES_CONST_EQ":  true,
		"BYTES_CONST_NE":  true,
	}
	for name, value := range want {
		ent := res.PackageMember(res.PackageByPath("main"), name)
		if ent == 0 {
			t.Fatalf("const %q not found", name)
		}
		lit, ok := res.ConstValueOf(ent)
		if !ok || lit.Kind != sem.LitBool {
			t.Fatalf("%s: value = %+v, %v, want a Bool literal", name, lit, ok)
		}
		if lit.Bool != value {
			t.Errorf("%s = %v, want %v", name, lit.Bool, value)
		}
	}
}

// Const evaluation orders String and Bytes by their bytes, the order the
// runtime `compareTo` uses: unsigned lexicographic, shorter prefix first.
func TestConstStringAndBytesOrdering(t *testing.T) {
	t.Parallel()
	src := `const STRING_LT: Bool = "abc" < "abd"
const STRING_LT_FALSE: Bool = "abd" < "abc"
const STRING_LE: Bool = "abc" <= "abc"
const STRING_LE_FALSE: Bool = "abd" <= "abc"
const STRING_GT: Bool = "abd" > "abc"
const STRING_GT_FALSE: Bool = "abc" > "abd"
const STRING_GE: Bool = "abc" >= "abc"
const STRING_GE_FALSE: Bool = "abc" >= "abd"
const STRING_PREFIX_LT: Bool = "ab" < "abc"
const STRING_PREFIX_GT: Bool = "abc" > "ab"
const STRING_EMPTY_LT: Bool = "" < "a"
const STRING_EMPTY_GT: Bool = "" > "a"
const STRING_UTF8_GT_ASCII: Bool = "é" > "z"
const STRING_UTF8_LT_ASCII: Bool = "z" < "é"
const STRING_EQ: Bool = "abc" == "abc"
const STRING_NE: Bool = "abc" != "abc"
const STRING_LEFT: String = "abc"
const STRING_RIGHT: String = "abd"
const STRING_CONST_LT: Bool = STRING_LEFT < STRING_RIGHT
const STRING_CONST_GE: Bool = STRING_LEFT >= STRING_RIGHT
const BYTES_LT: Bool = b"abc" < b"abd"
const BYTES_LT_FALSE: Bool = b"abd" < b"abc"
const BYTES_LE: Bool = b"abc" <= b"abc"
const BYTES_LE_FALSE: Bool = b"abd" <= b"abc"
const BYTES_GT: Bool = b"abd" > b"abc"
const BYTES_GE: Bool = b"abc" >= b"abc"
const BYTES_GE_FALSE: Bool = b"abc" >= b"abd"
const BYTES_PREFIX_LT: Bool = b"ab" < b"abc"
const BYTES_EMPTY_LT: Bool = b"" < b"\x00"
const BYTES_HIGH_GT: Bool = b"\xff" > b"\x7f"
const BYTES_HIGH_LT: Bool = b"\x7f" < b"\xff"
const BYTES_LEFT: Bytes = b"abc"
const BYTES_RIGHT: Bytes = b"abd"
const BYTES_CONST_LT: Bool = BYTES_LEFT < BYTES_RIGHT
print "${STRING_LT}"
`
	main := &sem.Package{Path: "main"}
	main.Entry = syntax.Parse(token.NewFile("main/main.kg", []byte(src)))
	main.Files = []*syntax.Tree{main.Entry}
	res := sem.CheckWith(&sem.Module{Packages: append(semfixture.LoadStd(t, "../../../std"), main)}, schema.GenerateDerive)
	if res.HasErrors() {
		t.Fatalf("unexpected errors:\n%s", res.Render())
	}
	want := map[string]bool{
		"STRING_LT":            true,
		"STRING_LT_FALSE":      false,
		"STRING_LE":            true,
		"STRING_LE_FALSE":      false,
		"STRING_GT":            true,
		"STRING_GT_FALSE":      false,
		"STRING_GE":            true,
		"STRING_GE_FALSE":      false,
		"STRING_PREFIX_LT":     true,
		"STRING_PREFIX_GT":     true,
		"STRING_EMPTY_LT":      true,
		"STRING_EMPTY_GT":      false,
		"STRING_UTF8_GT_ASCII": true,
		"STRING_UTF8_LT_ASCII": true,
		"STRING_EQ":            true,
		"STRING_NE":            false,
		"STRING_CONST_LT":      true,
		"STRING_CONST_GE":      false,
		"BYTES_LT":             true,
		"BYTES_LT_FALSE":       false,
		"BYTES_LE":             true,
		"BYTES_LE_FALSE":       false,
		"BYTES_GT":             true,
		"BYTES_GE":             true,
		"BYTES_GE_FALSE":       false,
		"BYTES_PREFIX_LT":      true,
		"BYTES_EMPTY_LT":       true,
		"BYTES_HIGH_GT":        true,
		"BYTES_HIGH_LT":        true,
		"BYTES_CONST_LT":       true,
	}
	for name, value := range want {
		ent := res.PackageMember(res.PackageByPath("main"), name)
		if ent == 0 {
			t.Fatalf("const %q not found", name)
		}
		lit, ok := res.ConstValueOf(ent)
		if !ok || lit.Kind != sem.LitBool {
			t.Fatalf("%s: value = %+v, %v, want a Bool literal", name, lit, ok)
		}
		if lit.Bool != value {
			t.Errorf("%s = %v, want %v", name, lit.Bool, value)
		}
	}
}

// Ordering comparisons still reject mixed String/Bytes operands and other
// operators on them with E238.
func TestConstStringAndBytesOrderingRejectsInvalidOperands(t *testing.T) {
	t.Parallel()
	src := `const MIXED_LT: Bool = "a" < b"a"
const MIXED_GE: Bool = b"a" >= "a"
const CONCAT: Bool = "a" + "b" == "ab"
print "${MIXED_LT}"
`
	main := &sem.Package{Path: "main"}
	main.Entry = syntax.Parse(token.NewFile("main/main.kg", []byte(src)))
	main.Files = []*syntax.Tree{main.Entry}
	res := sem.CheckWith(&sem.Module{Packages: append(semfixture.LoadStd(t, "../../../std"), main)}, schema.GenerateDerive)
	out := res.Render()
	if !res.HasErrors() || strings.Count(out, "E238") != 3 {
		t.Fatalf("expected three E238 diagnostics, got:\n%s", out)
	}
}
