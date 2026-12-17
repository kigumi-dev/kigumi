package sem_test

import (
	"strings"
	"testing"
)

func TestNegatedShortCircuitDoesNotLeakFacts(t *testing.T) {
	t.Parallel()
	const src = `type K = A(Int) | B

fn main() {
    let mut x: K = B
    if !(x is A(n) && false) {
        let s = match x { A(m) -> "A${m}" }
        print s
    }
}
`
	if out := checkBlocking(t, "", src).Render(); !strings.Contains(out, "E814") {
		t.Fatalf("expected E814, got:\n%s", out)
	}
}

func TestMatchGuardInvocationDropsEntryFacts(t *testing.T) {
	t.Parallel()
	const src = `type K = A(Int) | B

fn main() {
    let mut x: K = A(7)
    if x is A(_) {
        match 0 {
            _ if { x = B; false } -> {}
            _ -> {
                let s = match x { A(m) -> "A${m}" }
                print s
            }
        }
    }
}
`
	if out := checkBlocking(t, "", src).Render(); !strings.Contains(out, "E814") {
		t.Fatalf("expected E814, got:\n%s", out)
	}
}
