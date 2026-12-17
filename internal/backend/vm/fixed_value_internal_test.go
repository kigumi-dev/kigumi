package vm

import "testing"

func fixedInts(n int) []*obj {
	items := make([]*obj, n)
	for i := range items {
		items[i] = mkInt(int64(i), 0)
	}
	return items
}

func TestPackedFixedReadsWritesAndCopiesInPlace(t *testing.T) {
	t.Parallel()
	m := &Machine{sh: newShared()}
	a := m.pack(mkFixed(fixedInts(packMin)))
	if !a.isPacked() || len(a.fields) != 0 || len(a.fixed().raw) != packMin {
		t.Fatalf("a fixed array of %d scalars is not packed: packed=%v fields=%d", packMin, a.isPacked(), len(a.fields))
	}
	if got := m.indexCore(a, mkInt(3, 0)).i; got != 3 || !a.isPacked() {
		t.Fatalf("read of element 3 = %d (packed %v)", got, a.isPacked())
	}
	m.setIndexCore(a, mkInt(3, 0), mkInt(99, 0))
	if got := m.indexCore(a, mkInt(3, 0)).i; got != 99 || !a.isPacked() {
		t.Fatalf("after a store, element 3 = %d (packed %v)", got, a.isPacked())
	}
	c := m.copy(a)
	if c.k != kFixed || !c.isPacked() {
		t.Fatalf("copy of a packed array is kind %v, packed %v", c.k, c.isPacked())
	}
	m.setIndexCore(a, mkInt(3, 0), mkInt(7, 0))
	if got := m.indexCore(c, mkInt(3, 0)).i; got != 99 {
		t.Fatalf("the copy saw the original's later store: %d", got)
	}
}

func TestPackedFixedExpandsOnAStoreOfAnotherShape(t *testing.T) {
	t.Parallel()
	m := &Machine{sh: newShared()}
	a := m.pack(mkFixed(fixedInts(packMin)))
	m.setIndexCore(a, mkInt(1, 0), mkInt(5, 8))
	if a.isPacked() || len(a.fields) != packMin || deref(a.fields[1]).i != 5 || deref(a.fields[2]).i != 2 {
		t.Fatalf("a store of another integer kind left packed=%v, %d fields", a.isPacked(), len(a.fields))
	}
	b := m.pack(mkFixed(fixedInts(packMin)))
	if deref(b); b.isPacked() || len(b.fields) != packMin {
		t.Fatalf("deref left the array packed")
	}
}

func TestSmallFixedStaysItsOwnKind(t *testing.T) {
	t.Parallel()
	m := &Machine{sh: newShared()}
	a := m.pack(mkFixed(fixedInts(packMin - 1)))
	if a.k != kFixed || a.isPacked() || !a.isItems() {
		t.Fatalf("a short array is kind %v, packed %v", a.k, a.isPacked())
	}
	c := m.copy(a)
	if c.k != kFixed || len(c.fields) != packMin-1 || c == a {
		t.Fatalf("copy is kind %v with %d fields, aliasing=%v", c.k, len(c.fields), c == a)
	}
	arr := m.copy(mkArray(fixedInts(2)))
	if arr.k != kArray {
		t.Fatalf("a copied Array became kind %v", arr.k)
	}
}

func TestFillPackedBuildsLongScalarRunsWithoutElementObjects(t *testing.T) {
	t.Parallel()
	m := &Machine{sh: newShared()}
	a := m.fillPacked(mkInt(7, 0), int64(packMin)*1000)
	if a == nil || !a.isPacked() || len(a.fields) != 0 || len(a.fixed().raw) != packMin*1000 || a.fixed().raw[packMin*999] != 7 {
		t.Fatalf("a long run of one scalar is not built packed: %+v", a)
	}
	if m.fillPacked(mkInt(7, 0), int64(packMin)-1) != nil {
		t.Error("a short run stays element objects")
	}
	if m.fillPacked(mkStr([]byte("x")), int64(packMin)) != nil {
		t.Error("only scalars pack")
	}
	b := m.fillPacked(mkBool(true), int64(packMin))
	if b == nil || m.indexCore(b, mkInt(5, 0)).b != true {
		t.Error("a packed bool run reads back")
	}
}
