package sem_test

import (
	"testing"

	"kigumi/internal/compiler/sem"
)

// A list literal that allocates is explained by its source, not by the prelude function it lowers to.
func TestOpExplainNamesTheArrayLiteral(t *testing.T) {
	t.Parallel()
	r := checkOp(t, `
fn f[T: Copy](s: T) -> usize {
    let b = [s, s]
    b.len()
}

let n = f("a")
`)
	chain := r.ExplainOpFact(findFn(t, r, "f"), sem.FactAlloc)
	if !chain.Maybe || len(chain.Chain) != 1 || chain.Chain[0].Text != "builds `[s, s]`, which may allocate" {
		t.Fatalf("chain = %+v", chain)
	}
}
