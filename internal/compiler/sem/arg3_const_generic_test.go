package sem_test

import (
	"strings"
	"testing"
)

// A const generic parameter is a compile-time constant, so a comptime block
// in the function's own body may read it.
func TestComptimeReadsConstGenericParameter(t *testing.T) {
	t.Parallel()
	const src = `fn table[const N: usize]() -> usize {
    comptime { N * 2 }
}

fn main() {
    let _ = table[8]()
}
`
	if out := checkBlocking(t, "", src).Render(); out != "" {
		t.Fatalf("a const generic parameter must be usable in comptime, got:\n%s", out)
	}
}

// A block in a lambda is lowered as part of the closure, where the parameter
// is captured as an ordinary runtime local again.
func TestComptimeConstParameterInLambdaIsRuntime(t *testing.T) {
	t.Parallel()
	const src = `fn table[const N: usize]() -> usize {
    let f = () => comptime { N }
    f()
}

fn main() {
    let _ = table[8]()
}
`
	out := checkBlocking(t, "", src).Render()
	if !strings.Contains(out, "E921") || !strings.Contains(out, "`N` is a runtime value") {
		t.Fatalf("expected E921 for the captured parameter, got:\n%s", out)
	}
}
