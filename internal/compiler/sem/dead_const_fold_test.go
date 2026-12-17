package sem_test

import (
	"strings"
	"testing"
)

// CAND-12: code a constant condition proves unreachable never runs, so its
// constant folding must stay lazy instead of rejecting e.g. division by zero.
func TestDeadBranchSkipsConstantFoldFailures(t *testing.T) {
	t.Parallel()
	accept := map[string]string{
		"and-rhs":         `fn main() -> Void { let a = false && (1/0 == 0) }`,
		"or-rhs":          `fn main() -> Void { let a = true || (1/0 == 0) }`,
		"if-false":        `fn main() -> Void { if false { let b = 1/0 } }`,
		"if-true-else":    `fn main() -> Void { if true { } else { let b = 1/0 } }`,
		"folded-cond":     `fn main() -> Void { if 1 > 2 { let b = 1/0 } }`,
		"negated-cond":    `fn main() -> Void { if !false { } else { let b = 1/0 } }`,
		"for-false":       `fn main() -> Void { for false { let b = 1/0 } }`,
		"annotated-int":   `fn main() -> Void { if false { let b: u8 = 1/0 } }`,
		"annotated-float": `fn main() -> Void { if false { let b: f32 = 1.0/0.0 } }`,
		"const-cond":      "const F: Bool = false\nfn main() -> Void { if F { let b = 1/0 } }",
		"nested-branch":   `fn main() -> Void { if false { if true { let b = 1/0 } } }`,
	}
	for name, src := range accept {
		if res := checkBlocking(t, "", src); res.HasErrors() {
			t.Errorf("%s: unreachable constant folding must stay quiet, got:\n%s", name, res.Render())
		}
	}
}

// A context that demands a compile-time value still evaluates it: reachable
// code, a const item, and an explicit comptime block.
func TestReachableConstantDivisionStillRejected(t *testing.T) {
	t.Parallel()
	reject := map[string]string{
		"plain":            `fn main() -> Void { let a = 1/0 }`,
		"annotated":        `fn main() -> Void { let a: Int = 1/0 }`,
		"if-true":          `fn main() -> Void { if true { let b = 1/0 } }`,
		"and-live":         `fn main() -> Void { let a = true && (1/0 == 0) }`,
		"or-live":          `fn main() -> Void { let a = false || (1/0 == 0) }`,
		"after-dead":       "fn main() -> Void { let a = false && (1/0 == 0)\n let z = 1/0 }",
		"const-item":       "const C: Int = 1/0\nfn main() -> Void { }",
		"comptime-in-dead": `fn main() -> Void { if false { let a = comptime { 1/0 } } }`,
	}
	for name, src := range reject {
		if out := checkBlocking(t, "", src).Render(); !strings.Contains(out, "E240") {
			t.Errorf("%s: expected E240, got:\n%s", name, out)
		}
	}
}

// Laziness covers evaluation only: a dead branch is still type-checked.
func TestDeadBranchStillTypeChecks(t *testing.T) {
	t.Parallel()
	src := `fn main() -> Void { if false { let b = 1 + true } }`
	if out := checkBlocking(t, "", src).Render(); !strings.Contains(out, "E400") {
		t.Errorf("dead branch must still be typed, got:\n%s", out)
	}
}
