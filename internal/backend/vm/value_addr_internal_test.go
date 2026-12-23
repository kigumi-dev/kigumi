package vm

import (
	"sync/atomic"
	"testing"

	midir "kigumi/internal/compiler/mir/ir"
)

func TestOverwriteReplacesTheValueInPlaceForEveryHolder(t *testing.T) {
	m := &Machine{sh: newShared()}
	dst := mkFixed(fixedInts(3))
	alias := dst
	src := mkFixed([]*obj{mkInt(7, 0), mkInt(8, 0), mkInt(9, 0)})
	m.overwrite(dst, src)
	for i, want := range []int64{7, 8, 9} {
		if got := deref(alias.fields[i]).i; got != want {
			t.Errorf("element %d = %d, want %d", i, got, want)
		}
	}
	m.setIndexCore(src, mkInt(0, 0), mkInt(1, 0))
	if got := deref(dst.fields[0]).i; got != 7 {
		t.Errorf("the source's later store reached the destination: %d", got)
	}
}

func TestOwnSlotCopiesAnElementAnotherLocalShares(t *testing.T) {
	m := &Machine{sh: newShared()}
	child := mkFixed(fixedInts(2))
	parent := mkRecord(0, []*obj{child})
	held := retain(child)
	view := m.ownSlot(parent, 0, lent(retain(child)))
	if view == child || parent.fields[0] != view {
		t.Fatalf("a shared element was handed out as it was")
	}
	m.setIndexCore(view, mkInt(0, 0), mkInt(9, 0))
	if got := deref(held.fields[0]).i; got != 0 {
		t.Errorf("a write through the view reached the other holder: %d", got)
	}
	alone := mkRecord(0, []*obj{mkFixed(fixedInts(2))})
	if v := m.ownSlot(alone, 0, lent(retain(alone.fields[0]))); v != alone.fields[0] {
		t.Errorf("an element nobody shares was copied")
	}
}

func TestOwnRootLeavesALentParameterAloneAndCopiesAnOwnedOne(t *testing.T) {
	m := &Machine{sh: newShared()}
	f := &midir.Func{Locals: []midir.Local{{Borrowed: true}, {}}, Direct: []bool{true, true}}
	shared := retain(mkFixed(fixedInts(2)))
	fr := &frame{f: f, locals: []*obj{shared, shared}}
	m.ownRoot(fr, 0)
	if fr.locals[0] != shared || atomic.LoadInt32(&shared.rc) != 2 {
		t.Fatalf("a lent parameter was copied or released: rc %d", shared.rc)
	}
	m.ownRoot(fr, 1)
	if fr.locals[1] == shared || atomic.LoadInt32(&shared.rc) != 1 {
		t.Fatalf("an owned local sharing its value kept it: rc %d", shared.rc)
	}
}

func TestNestedViewsLeaveEveryCountAsTheyFoundIt(t *testing.T) {
	m := &Machine{sh: newShared()}
	leaf := mkFixed(fixedInts(2))
	mid := mkRecord(0, []*obj{leaf, mkInt(3, 0)})
	top := mkFixed([]*obj{mid, mkRecord(0, []*obj{mkFixed(fixedInts(2)), mkInt(4, 0)})})
	for round := 0; round < 3; round++ {
		v := m.ownSlot(top, 0, lent(m.indexCore(top, mkInt(0, 0))))
		if m.ownSlot(v, 0, lent(m.field(v, 0))) != leaf {
			t.Fatalf("the leaf view is another object")
		}
	}
	for _, o := range []*obj{top, mid, leaf} {
		if got := atomic.LoadInt32(&o.rc); got != 1 {
			t.Errorf("a repeated nested view left rc %d", got)
		}
	}
}
