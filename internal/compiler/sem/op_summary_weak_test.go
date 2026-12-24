package sem_test

import (
	"testing"
)

func TestOpSummaryWeakDropReleases(t *testing.T) {
	t.Parallel()
	r := checkOp(t, `
import alloc from std/alloc

pub fn dropWeak(w: alloc.Weak[Int]) {
}

let n = 1
`)
	if f, _ := opFacts(r, "dropWeak"); !has(f, "release") {
		t.Fatalf("dropping a Weak frees the control block, got %v", f)
	}
}

func TestInterruptHandlerWeakDrop(t *testing.T) {
	t.Parallel()
	res := checkIsr(t, `
import alloc from std/alloc

fn dropWeak(w: alloc.Weak[Int]) {
}

export(interrupt) {
    pub fn tick() {
        let s = alloc.Shared.new(1)
        dropWeak(s.downgrade())
    }
}
`)
	if !res.HasErrors() {
		t.Fatalf("a handler that drops a Weak must be rejected:\n%s", res.Render())
	}
}
