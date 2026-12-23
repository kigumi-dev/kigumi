package token

import "testing"

func TestReservedIDsDoNotMoveOtherFiles(t *testing.T) {
	var s SourceStore
	s.Reserve(4)
	own := NewFile("own.kg", nil)
	if id := s.Add(own); id != 5 {
		t.Fatalf("first ordinary file got ID %d, want 5", id)
	}
	std := NewFile("std/a.kg", nil)
	s.AddAt(2, std)
	if s.File(2) != std || std.ID != 2 || s.File(5) != own {
		t.Fatal("AddAt disturbed the store")
	}
	p := s.Prefix()
	if p.File(2) != std || p.File(5) != nil || p.Add(NewFile("x.kg", nil)) != 5 {
		t.Fatal("Prefix keeps more or less than the reserved IDs")
	}
	if c := s.Clone(); c.File(5) != own || c.Reserved() != 4 {
		t.Fatal("Clone lost files or the reservation")
	}
}
