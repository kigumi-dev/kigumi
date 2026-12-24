package sem_test

import (
	"testing"

	"kigumi/internal/compiler/sem"
	"kigumi/internal/compiler/syntax"
	"kigumi/internal/devkit/semfixture"
	"kigumi/internal/lang/token"
	"kigumi/internal/toolchain/contract/schema"
)

func TestOpSummaryDropOfTypeParameter(t *testing.T) {
	t.Parallel()
	r := checkOp(t, `
pub type Loud = resource {
    pub id Int
}

fn Loud.drop(move self) {
    print "flush ${self.id}"
}

pub fn consume[T](v: T) {
}

pub fn outer[T](v: T) {
    consume(v)
}

pub fn useLoud() {
    consume(Loud { id: 1 })
}

pub fn useInt() {
    consume(1)
}

pub fn useOuterInt() {
    outer(1)
}

let n = 1
`)
	if f, un := opFacts(r, "consume"); len(f) != 0 || !un {
		t.Fatalf("consume holds only the drop of T, got facts %v unresolved %v", f, un)
	}
	if f, un := opFacts(r, "outer"); len(f) != 0 || !un {
		t.Fatalf("outer passes T on, got facts %v unresolved %v", f, un)
	}
	for _, name := range []string{"useInt", "useOuterInt"} {
		if f, un := opFacts(r, name); len(f) != 0 || un {
			t.Errorf("%s: Int has no drop, got facts %v unresolved %v", name, f, un)
		}
	}
	f, un := opFacts(r, "useLoud")
	if !has(f, "perform I/O") || un {
		t.Fatalf("useLoud runs Loud.drop, got %v unresolved %v", f, un)
	}
	for _, st := range r.OpSummaryOf(findFnIn(r, "useLoud")).Facts {
		if st.Unknown {
			t.Errorf("useLoud: %s must be known", st.Fact)
		}
	}
}

func TestOpSummaryCallbackIsAConditionUntilSettled(t *testing.T) {
	t.Parallel()
	r := checkOp(t, `
pub fn applyTo(x: Int, f: fn(Int) -> Int) -> Int {
    f(x)
}

fn inc(x: Int) -> Int {
    x + 1
}

pub fn usePure() -> Int {
    applyTo(1, inc)
}

pub fn forward(g: fn(Int) -> Int) -> Int {
    applyTo(1, g)
}

let n = 1
`)
	j := r.OpSummaryOf(findFnIn(r, "applyTo"))
	if !j.Unresolved || len(j.Conditional) != 1 || j.Conditional[0].Kind != "param" || j.Conditional[0].Name != "f" {
		t.Fatalf("applyTo must carry the call of `f` as a condition, got %+v", j.Conditional)
	}
	if _, un := opFacts(r, "usePure"); un {
		t.Fatal("usePure binds f to inc, nothing is left to settle")
	}
	j = r.OpSummaryOf(findFnIn(r, "forward"))
	if len(j.Conditional) != 1 || j.Conditional[0].Name != "g" {
		t.Fatalf("forward waits on its own g, not on applyTo's f: %+v", j.Conditional)
	}
}

func TestOpSummaryConditionAcrossPackages(t *testing.T) {
	t.Parallel()
	lib := &sem.Package{Path: "applylib"}
	lib.Entry = syntax.Parse(token.NewFile("applylib/applylib.kg", []byte(`
pub fn applyTo(x: Int, f: fn(Int) -> Int) -> Int {
    f(x)
}
`)))
	lib.Files = []*syntax.Tree{lib.Entry}
	main := &sem.Package{Path: "main"}
	main.Entry = syntax.Parse(token.NewFile("main/main.kg", []byte(`
import lib from applylib

fn inc(x: Int) -> Int {
    x + 1
}

pub fn usePure() -> Int {
    lib.applyTo(1, inc)
}

let n = 1
`)))
	main.Files = []*syntax.Tree{main.Entry}
	r := sem.CheckWith(&sem.Module{Packages: append(semfixture.LoadStd(t, "../../../std"), lib, main)}, schema.GenerateDerive)
	if r.HasErrors() {
		t.Fatalf("unexpected errors:\n%s", r.Render())
	}
	if _, un := opFacts(r, "usePure"); un {
		t.Fatal("a callback bound across packages settles the dependency too")
	}
	if _, un := opFacts(r, "applyTo"); !un {
		t.Fatal("applyTo itself stays conditional")
	}
}
