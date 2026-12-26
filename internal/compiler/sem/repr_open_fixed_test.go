package sem_test

import (
	"fmt"
	"strings"
	"testing"

	"kigumi/internal/compiler/sem"
)

// A recursive sum of n variants is opened in work bounded by its (type, depth) pairs, not by n to the depth.
func TestOpenFixedWorkIsBoundedByTypeAndDepth(t *testing.T) {
	t.Parallel()
	const n = 60
	var b strings.Builder
	b.WriteString("import alloc from std/alloc\n\ntype Node = Leaf(m: Int)")
	for i := range n {
		fmt.Fprintf(&b, " | H%d(kid: alloc.Box[Node])", i)
	}
	b.WriteString("\n")
	res := checkRepr(t, b.String())
	if res.OpenFixed(mainType(t, res, "Node")) {
		t.Fatal("Node has no open array")
	}
	if got, limit := sem.OpenFixedMemoLen(res), 8*(n+8); got > limit {
		t.Errorf("%d settled pairs, want at most %d", got, limit)
	}
}
