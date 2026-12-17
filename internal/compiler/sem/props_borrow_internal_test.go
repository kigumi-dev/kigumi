package sem

import "testing"

func borrowClosure(r *Result, captures ...EntityID) EntityID {
	id := EntityID(len(r.Entities))
	info := ClosureInfo{}
	for _, capture := range captures {
		info.Captures = append(info.Captures, Capture{Local: capture, Mode: CapMove})
	}
	r.Entities = append(r.Entities, Entity{Kind: EntClosure, Type: r.Types.Closure(id), Detail: r.addClosure(info)})
	return id
}

func TestBorrowQuerySeesLaterClosureCaptures(t *testing.T) {
	t.Parallel()
	r := &Result{Types: newTypeTable(64), Entities: []Entity{{}, {Type: 0}}}
	r.Entities[1].Type = r.Types.Ref(TyI64, false)
	inner := borrowClosure(r)
	outer := borrowClosure(r, inner)
	wrapped := r.Types.Iface(0, []TypeID{r.Entities[outer].Type})
	if r.HoldsBorrow(wrapped) {
		t.Fatal("empty captures hold no borrow")
	}
	r.closure(inner).Captures = []Capture{{Local: 1, Mode: CapMove}}
	if !r.HoldsBorrow(wrapped) {
		t.Fatal("an enclosing type retained the old capture result")
	}
	r.closure(inner).Immediate = true
	if r.HoldsBorrow(wrapped) {
		t.Fatal("an immediate closure retained the borrowed result")
	}
}

func TestBorrowQuerySharedClosureGraph(t *testing.T) {
	t.Parallel()
	r := &Result{Types: newTypeTable(64), Entities: []Entity{{}}}
	a, b := borrowClosure(r), borrowClosure(r)
	for range 80 {
		a, b = b, borrowClosure(r, a, b)
	}
	if r.HoldsBorrow(r.Entities[b].Type) {
		t.Fatal("owned closure captures hold no borrow")
	}
	leaf := EntityID(len(r.Entities))
	r.Entities = append(r.Entities, Entity{Type: r.Types.Ref(TyI64, false)})
	r.closure(1).Captures = []Capture{{Local: leaf, Mode: CapMove}}
	if !r.HoldsBorrow(r.Entities[b].Type) {
		t.Fatal("the shared graph lost a borrowed leaf")
	}
}
