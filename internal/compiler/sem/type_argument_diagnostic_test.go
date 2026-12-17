package sem_test

import (
	"strings"
	"testing"

	"kigumi/internal/compiler/sem"
)

func TestFunctionTypeArgumentDiagnostic(t *testing.T) {
	t.Parallel()
	for _, res := range []*sem.Result{
		checkArgon(t, "fn value() -> Int { 1 }\nfn f() { let xs = Array.empty[value]() }"),
		checkDiagnosticPackages(t, "pub fn value() -> Int { 1 }", "import lib from lib\nfn f() { let xs = Array.empty[lib.value]() }"),
	} {
		out := res.Render()
		if !strings.Contains(out, "E126") || strings.Contains(out, "E100") || strings.Contains(out, "E103") {
			t.Fatalf("function treated as missing name:\n%s", out)
		}
	}
}
