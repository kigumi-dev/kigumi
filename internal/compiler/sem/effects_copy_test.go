package sem_test

import (
	"strings"
	"testing"

	"kigumi/internal/compiler/sem"
)

func TestChargeCopiesReportsWhatItBreaks(t *testing.T) {
	t.Parallel()
	res := checkIsr(t, `
fn quiet(n: Int) -> Int {
    n
}

fn claims(n: Int) -> Int {
    quiet(n)
}

fn other(n: Int) -> Int {
    n
}

export(interrupt) {
    pub fn tick() {
        let _ = quiet(1)
    }
}
`)
	if res.HasErrors() {
		t.Fatalf("unexpected errors before the charge:\n%s", res.Render())
	}
	main := res.PackageByPath("main")
	quiet, other := res.PackageMember(main, "quiet"), res.PackageMember(main, "other")
	e := res.Entity(quiet)
	site := sem.CopySite{Owner: quiet, File: e.File, Node: e.Node, Type: sem.TyBytes}
	res.ChargeCopies([]sem.CopySite{site})
	res.ChargeCopies([]sem.CopySite{site})
	out := res.Render()
	if want := "error[E1080]: export(interrupt) handler `tick` may allocate"; !strings.Contains(out, want) {
		t.Errorf("missing %q in:\n%s", want, out)
	}
	if n := strings.Count(out, "error["); n != 1 {
		t.Errorf("got %d errors, want 1:\n%s", n, out)
	}
	if res.Summary(quiet).Noalloc || !res.Summary(other).Noalloc {
		t.Errorf("only quiet should lose its allocation-free summary")
	}
	ex := res.ExplainOpFact(quiet, sem.FactAlloc)
	if !ex.Maybe || !strings.Contains(ex.Chain[len(ex.Chain)-1].Text, "copies `Bytes` into a box of its own") {
		t.Errorf("explain = %+v", ex)
	}
}
