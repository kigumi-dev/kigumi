package lsp

import (
	"testing"

	"kigumi/internal/compiler/sem"
)

// describe must stay panic-free and produce a label for a function whose
// signature never resolved (poison function) or that lacks an `fn` marker.
func TestDescribeFunctionWithoutSignature(t *testing.T) {
	for _, sig := range []sem.TypeID{0, sem.TyI64} {
		res := &sem.Result{
			Entities: []sem.Entity{{Kind: sem.EntFn, Name: "dup"}},
			Fns:      []sem.FnInfo{{Sig: sig}},
		}
		if got := describe(res, 0, 0); got != "fn dup" {
			t.Fatalf("describe with sig %v = %q, want %q", sig, got, "fn dup")
		}
	}
}
