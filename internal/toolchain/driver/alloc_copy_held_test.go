package driver_test

import (
	"strings"
	"testing"

	"kigumi/internal/compiler/sem"
)

const heldCopySrc = `type Nm = {
    pub name String
    pub mut n Int
}

%sfn hold(n: Nm) -> Nm {
    let m = n
    m
}

fn main() -> Void! {
    print "${hold(Nm { name: "a", n: 1 }).n}"
}
`

func TestExplainNamesAHeldCopy(t *testing.T) {
	t.Parallel()
	a := analyzeModule(t, strings.Replace(heldCopySrc, "%s", "", 1), false, 0)
	if a.Res.HasErrors() {
		t.Fatalf("unexpected errors:\n%s", a.Res.Render())
	}
	ex := a.Res.ExplainOpFact(mainFn(t, a.Res, "hold"), sem.FactAlloc)
	if !ex.Maybe {
		t.Fatalf("hold does not report an allocation")
	}
	if last := ex.Chain[len(ex.Chain)-1].Text; !strings.Contains(last, "copies `Nm` into a box of its own here, because the local keeps its own value") {
		t.Errorf("chain %+v does not end at the held copy", ex.Chain)
	}
}

func TestAllocFreePassesABytesParameterOn(t *testing.T) {
	t.Parallel()
	src := "fn sameStart(a: Bytes, b: Bytes) -> Bool {\n    a.startsWith(b)\n}\n\nfn main() -> Void! {\n    print \"${sameStart(\"abc\".toBytes(), \"ab\".toBytes())}\"\n}\n"
	if out := checkAllocClaim(t, src); strings.Contains(out, "error[") {
		t.Fatalf("a Bytes copy is a retain, yet:\n%s", out)
	}
}

func TestStdBytesPrefixHelpersCopyNothing(t *testing.T) {
	t.Parallel()
	src := "fn main() -> Void! {\n    let b = \"abc\".toBytes()\n    print \"${b.startsWith(\"ab\".toBytes())} ${b.endsWith(\"bc\".toBytes())}\"\n}\n"
	if out := checkAllocClaim(t, src); strings.Contains(out, "error[") {
		t.Fatalf("unexpected errors:\n%s", out)
	}
}

const swapSrc = `type Nm = {
    pub name String
    pub mut n Int
}

type V = {
    pub mut a Nm
    pub mut c Nm
}

fn swap(w: &mut V) {
    let t = w.a
    w.a = w.c
    w.c = t
}

fn mk() -> V {
    V { a: Nm { name: "a", n: 1 }, c: Nm { name: "c", n: 2 } }
}

fn run() -> Int {
    let mut w = mk()
    %s
    w.a.n = 5
    w.a.n + w.c.n
}

print "ok=${run()}"
`

func TestSwapStoresMoveTheirValue(t *testing.T) {
	t.Parallel()
	if testCompiler().CCompiler() == nil {
		t.Skip("no C compiler")
	}
	swapped := nativeAllocs(t, strings.Replace(swapSrc, "%s", "swap(&mut w)\n    swap(&mut w)", 1))
	plain := nativeAllocs(t, strings.Replace(swapSrc, "%s", "", 1))
	if swapped != plain {
		t.Errorf("two swaps allocate: %d allocations, %d without them", swapped, plain)
	}
}

const arrayGetSrc = `type Nm = {
    pub name String
    pub mut n Int
}

fn nth(arr: &Array[Nm], i: usize) -> Int {
    match arr.get(i) {
        Some(k) -> k.n
        None -> 0
    }
}

fn nthInt(arr: &Array[Int], i: usize) -> Int {
    match arr.get(i) {
        Some(k) -> k
        None -> 0
    }
}

fn main() -> Void! {
    let a = Array.of(Nm { name: "a", n: 1 })
    print "${nth(&a, 0)} ${nthInt(&Array.of(1), 0)}"
}
`

func TestArrayGetOptionSummary(t *testing.T) {
	t.Parallel()
	wantAllocFree(t, arrayGetSrc, map[string]bool{"nth": false, "nthInt": true})
}
