package diag

import "testing"

func TestBagKeepsErrorsAtLimit(t *testing.T) {
	var b Bag
	b.Limit = 1
	b.Add(Warnf(Location{}, "warning"))
	b.Add(Errorf(Location{}, "error"))
	if !b.HasErrors() || b.Len() != 1 || b.Sorted()[0].Msg != "error" {
		t.Fatalf("bag after warning/error: %+v errors=%v", b.Sorted(), b.HasErrors())
	}
	var b2 Bag
	b2.Limit = 1
	b2.Add(Errorf(Location{}, "error"))
	b2.Add(Warnf(Location{}, "warning"))
	if !b2.HasErrors() || b2.Len() != 1 || b2.Sorted()[0].Msg != "error" {
		t.Fatalf("bag after error/warning: %+v errors=%v", b2.Sorted(), b2.HasErrors())
	}
	var b3 Bag
	b3.Limit = 1
	b3.Add(Errorf(Location{}, "first"))
	b3.Add(Errorf(Location{}, "second"))
	if !b3.HasErrors() {
		t.Fatal("dropped error made HasErrors false")
	}
}
