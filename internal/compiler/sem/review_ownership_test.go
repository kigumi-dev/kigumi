package sem_test

import (
	"testing"

	"kigumi/internal/compiler/sem"
	"kigumi/internal/lang/diag"
)

func requireOwnershipError(t *testing.T, r *sem.Result, code string) {
	t.Helper()
	found := false
	for _, file := range r.Files[1:] {
		for _, d := range r.Diagnostics(file.Tree) {
			if d.Severity != diag.Error {
				continue
			}
			if d.Code != code {
				t.Fatalf("unexpected error %s, wanted only %s\n%s", d.Code, code, r.Render())
			}
			found = true
		}
	}
	if !found {
		t.Fatalf("missing %s\n%s", code, r.Render())
	}
}
