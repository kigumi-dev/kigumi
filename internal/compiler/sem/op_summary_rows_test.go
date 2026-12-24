package sem_test

import (
	"testing"

	opdef "kigumi/internal/compiler/mir/ops"
	"kigumi/internal/compiler/sem"
)

func TestOpSummaryBodilessPureStdPrimitivesAreKnown(t *testing.T) {
	t.Parallel()
	r := checkOp(t, `
pub fn fresh() -> Array[Int] {
    Array.empty()
}

pub fn grow(xs: &mut Array[Int]) {
    xs.push(1)
}

let n = 1
`)
	for _, name := range []string{"fresh", "grow"} {
		j := r.OpSummaryOf(findFnIn(r, name))
		for _, f := range j.Facts {
			if f.Unknown {
				t.Errorf("%s: %s must come from the registry row, not stay unknown", name, f.Fact)
			}
		}
		if j.HasOpFact("perform I/O") || j.HasOpFact("block") || j.HasOpFact("spawn a task") {
			t.Errorf("%s: a pure array primitive does not do I/O, block or spawn: %+v", name, j.Facts)
		}
	}
}

func TestOffloadingCallbacksTakeTheirBlockFromTheRow(t *testing.T) {
	t.Parallel()
	for _, key := range sem.OffloadingCallbackKeys() {
		if row, ok := opdef.FactRowFor(key); !ok || !row.Has("block") {
			t.Errorf("%s runs its callback on a worker, so its stdops.reg row must say block", key)
		}
	}
	if _, ok := sem.HandSummaryFacts()["task.BlockingPool.run"]; ok {
		t.Error("BlockingPool.run must not keep a hand summary next to its registry row")
	}
}

func TestBodilessFactRowsAgreeWithHandTables(t *testing.T) {
	t.Parallel()
	for key, want := range sem.HandSummaryFacts() {
		row, ok := opdef.FactRowFor(key)
		if !ok {
			t.Errorf("%s has a hand summary but no stdops.reg row", key)
			continue
		}
		for _, f := range want {
			if !row.Has(f) {
				t.Errorf("%s: the hand summary says %s, the registry row omits it", key, f)
			}
		}
	}
}
