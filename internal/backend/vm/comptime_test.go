package vm_test

import (
	"fmt"
	"strings"
	"testing"

	"kigumi/internal/backend/vm"
	mirbuild "kigumi/internal/compiler/mir/build"
	mirplan "kigumi/internal/compiler/mir/plan"
	"kigumi/internal/compiler/sem"
)

// evalOneComptime checks a script with exactly one comptime block and
// evaluates it in the sandbox.
func evalOneComptime(t *testing.T, src string) (sem.Literal, error) {
	t.Helper()
	res := checkSource(t, src)
	if res.HasErrors() {
		t.Fatalf("check errors:\n%s", res.Render())
	}
	prog := mirbuild.Program(res)
	if len(prog.Comptime) != 1 {
		t.Fatalf("got %d comptime blocks, want 1", len(prog.Comptime))
	}
	if err := mirplan.Apply(prog, mirplan.Transform{Name: "plan-rc", Run: mirplan.RC}); err != nil {
		t.Fatalf("plan-rc: %v", err)
	}
	return vm.EvalComptime(prog, prog.Comptime[0])
}

// evalOneComptimeLimited is evalOneComptime with an explicit memory budget,
// so a charge-model test runs at a scale far below the 64 MiB default.
func evalOneComptimeLimited(t *testing.T, src string, memoryLimit int64) (sem.Literal, error) {
	t.Helper()
	res := checkSource(t, src)
	if res.HasErrors() {
		t.Fatalf("check errors:\n%s", res.Render())
	}
	prog := mirbuild.Program(res)
	if len(prog.Comptime) != 1 {
		t.Fatalf("got %d comptime blocks, want 1", len(prog.Comptime))
	}
	if err := mirplan.Apply(prog, mirplan.Transform{Name: "plan-rc", Run: mirplan.RC}); err != nil {
		t.Fatalf("plan-rc: %v", err)
	}
	return vm.EvalComptimeLimited(prog, prog.Comptime[0], memoryLimit)
}

// A non-terminating comptime block is a bounded compiler error, not a hang:
// the sandbox blocks host effects, and the step budget bounds CPU.
func TestComptimeInfiniteLoopFailsInstead(t *testing.T) {
	t.Parallel()
	_, err := evalOneComptime(t, "let x = comptime {\n    let mut i = 0\n    for true {\n        i = i + 1\n    }\n    i\n}\nprint \"${x}\"\n")
	if err == nil || !strings.Contains(err.Error(), "step limit") {
		t.Fatalf("err = %v, want a step-budget diagnostic", err)
	}
}

// A comptime block that recurses too deep gets a diagnostic, not a Go
// stack overflow.
func TestComptimeDeepRecursionFailsInstead(t *testing.T) {
	t.Parallel()
	_, err := evalOneComptime(t, "fn rec(n: Int) -> Int { if n <= 0 { 0 } else { 1 + rec(n - 1) } }\nlet n = comptime { rec(2000000) }\nprint \"n ${n}\"\n")
	if err == nil || !strings.Contains(err.Error(), "call depth limit") {
		t.Fatalf("err = %v, want a recursion-depth diagnostic", err)
	}
}

// A comptime block that keeps doubling a string is a bounded compiler
// error, not host RAM exhaustion: the memory budget is separate from the
// step budget above, and this loop is short on steps but grows without bound.
func TestComptimeMemoryLimitFailsInstead(t *testing.T) {
	t.Parallel()
	_, err := evalOneComptime(t, "let x = comptime {\n    let mut s = \"x\"\n    for _ in 0..40 {\n        s = \"${s}${s}\"\n    }\n    s\n}\nprint \"${x}\"\n")
	if err == nil || !strings.Contains(err.Error(), "memory limit") {
		t.Fatalf("err = %v, want a memory-budget diagnostic", err)
	}
}

// String.repeat builds its result by doubling through tryConcat, whose payload sits inside a Result:
// the budget must still see it before the next doubling allocates.
func TestComptimeStringRepeatFailsInstead(t *testing.T) {
	t.Parallel()
	_, err := evalOneComptime(t, "let x = comptime {\n    \"a\".repeat(1000000000000)\n}\nprint \"${x}\"\n")
	if err == nil || !strings.Contains(err.Error(), "memory limit") {
		t.Fatalf("err = %v, want a memory-budget diagnostic", err)
	}
}

// A comptime loop that builds and immediately drops a small record each
// iteration must not trip the memory budget: the budget bounds live bytes,
// not the cumulative volume ever allocated, so this stays cheap no matter
// how many iterations run.
func TestComptimeMemoryLimitTracksLiveNotCumulative(t *testing.T) {
	t.Parallel()
	_, err := evalOneComptime(t, "type Pair = {\n    pub a Int\n    pub b Int\n}\nlet x = comptime {\n    let mut count = 0\n    for i in 0..2000000 {\n        let r = Pair { a: i, b: i }\n        count = count + r.a\n    }\n    count\n}\nprint \"${x}\"\n")
	if err != nil {
		t.Fatalf("err = %v, want success (transient allocations must not accumulate)", err)
	}
}

// A comptime loop that builds and drops a fresh array each iteration via a
// pass-through primitive (array.Array.of, which just retains its argument)
// must not trip the memory budget: retaining an already-charged object must
// not double-charge it at the call-boundary site (calls.go).
func TestComptimeMemoryLimitIgnoresRetainedPassThrough(t *testing.T) {
	t.Parallel()
	_, err := evalOneComptime(t, "let x = comptime {\n    let mut total = 0\n    for i in 0..2000000 {\n        let a = Array.of(i)\n        total = total + i\n    }\n    total\n}\nprint \"${x}\"\n")
	if err != nil {
		t.Fatalf("err = %v, want success (retain pass-through must not double-charge)", err)
	}
}

// A comptime loop that grows one array in place via push must trip the
// memory budget too: push mutates its receiver in place and returns Void,
// so only its own chargeMemory(receiver) call (builtins.go) ever bills the
// growth.
func TestComptimeMemoryLimitCatchesArrayPushGrowth(t *testing.T) {
	t.Parallel()
	_, err := evalOneComptime(t, "let x = comptime {\n    let mut a = Array.empty[Int]()\n    for i in 0..9000000 {\n        a.push(i)\n    }\n    a.len()\n}\nprint \"${x}\"\n")
	if err == nil || !strings.Contains(err.Error(), "memory limit") {
		t.Fatalf("err = %v, want a memory-budget diagnostic", err)
	}
}

// An array element on the VM is a store slot plus the boxed value it points
// at, so the budget must bill a cell, not the 8-byte slot alone: the same
// block that fits in 128 bytes per element must be refused a budget of 8 or
// 16 (MEM-3 billed only the slot and let ~4x the named limit through).
func TestComptimeArrayChargeCoversBoxedCells(t *testing.T) {
	t.Parallel()
	const elems = 512
	src := `let x = comptime {
    let mut a = Array.empty[u8]()
    let mut i = 0
    for i < 512 {
        a.push(1)
        i = i + 1
    }
    a.len()
}
print "${x}"
`
	for _, tc := range []struct {
		perElem int64
		wantErr bool
	}{
		{8, true},
		{16, true},
		{128, false},
	} {
		lit, err := evalOneComptimeLimited(t, src, elems*tc.perElem)
		if tc.wantErr {
			if err == nil || !strings.Contains(err.Error(), "memory limit") {
				t.Errorf("%d bytes per element: err = %v, want a memory-budget diagnostic", tc.perElem, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%d bytes per element: err = %v, want success", tc.perElem, err)
			continue
		}
		if lit.Int == nil || lit.Int.Int64() != elems {
			t.Errorf("%d bytes per element: lit = %v, want %d", tc.perElem, lit, elems)
		}
	}
}

// nestedCopySource builds Leaf, L2..L<depth> record types, each reusing one
// value 8 times for its fields (all-Int, so every level is structurally
// Copy and the reuse is an ordinary auto-copy, not a move error), then
// pushes one instance into an array. Each level multiplies the live node
// count by 8, so depth alone controls how much one m.copy() call duplicates.
func nestedCopySource(depth int) string {
	var b strings.Builder
	b.WriteString("type Leaf = { pub a Int\npub b Int\npub c Int\npub d Int\npub e Int\npub f Int\npub g Int\npub h Int\n}\n")
	prevTy := "Leaf"
	for lvl := 2; lvl <= depth; lvl++ {
		name := fmt.Sprintf("L%d", lvl)
		fmt.Fprintf(&b, "type %s = {\n", name)
		for i := 0; i < 8; i++ {
			fmt.Fprintf(&b, "pub p%d %s\n", i, prevTy)
		}
		b.WriteString("}\n")
		prevTy = name
	}
	b.WriteString("fn mkLeaf(v: Int) -> Leaf { Leaf { a: v, b: v, c: v, d: v, e: v, f: v, g: v, h: v } }\n")
	prevFn, prevTy := "mkLeaf", "Leaf"
	for lvl := 2; lvl <= depth; lvl++ {
		name := fmt.Sprintf("L%d", lvl)
		fmt.Fprintf(&b, "fn mk%s(v: Int) -> %s { let l = %s(v); %s {", name, name, prevFn, name)
		for i := 0; i < 8; i++ {
			fmt.Fprintf(&b, " p%d: l,", i)
		}
		b.WriteString(" } }\n")
		prevFn, prevTy = "mk"+name, name
	}
	fmt.Fprintf(&b, "let x = comptime {\nlet big = %s(1)\nlet mut arr = Array.empty[%s]()\narr.push(big)\narr.len()\n}\nprint \"${x}\"\n", prevFn, prevTy)
	return b.String()
}

// A comptime block that builds a deeply nested, structurally Copy record
// and reuses it 8 times per level must trip the memory budget: copy()
// (value_life.go) charges every nested record's own approxSize, not just
// the outermost value's shallow size.
func TestComptimeMemoryLimitCatchesNestedStructuralCopy(t *testing.T) {
	t.Parallel()
	_, err := evalOneComptime(t, nestedCopySource(8))
	if err == nil || !strings.Contains(err.Error(), "memory limit") {
		t.Fatalf("err = %v, want a memory-budget diagnostic", err)
	}
}

// A comptime block that builds the same shape of nested Copy record, but
// shallow enough to stay well under the budget once every level is
// charged, must still succeed: charging nested copies must not make an
// ordinary small aggregate look bigger than it is.
func TestComptimeMemoryLimitAllowsSmallNestedStructuralCopy(t *testing.T) {
	t.Parallel()
	_, err := evalOneComptime(t, nestedCopySource(5))
	if err != nil {
		t.Fatalf("err = %v, want success (a small nested copy must stay under budget)", err)
	}
}

// A comptime loop that slices a large array and keeps every slice alive
// must trip the memory budget too: index() (ops_index.go) allocates a new
// backing buffer for the slice, which must be charged like any other
// allocation.
func TestComptimeMemoryLimitCatchesSliceGrowth(t *testing.T) {
	t.Parallel()
	_, err := evalOneComptime(t, "let x = comptime {\n    let mut big = Array.empty[Int]()\n    for i in 0..300000 {\n        big.push(i)\n    }\n    let mut store = Array.empty[Array[Int]]()\n    for _ in 0..40 {\n        let piece = big[0..300000]\n        store.push(piece)\n    }\n    store.len()\n}\nprint \"${x}\"\n")
	if err == nil || !strings.Contains(err.Error(), "memory limit") {
		t.Fatalf("err = %v, want a memory-budget diagnostic", err)
	}
}

// The sandbox refuses the clock: time.sleep is not fs/os/net but
// still reaches the host.
func TestComptimeSandboxBlocksClock(t *testing.T) {
	t.Parallel()
	_, err := evalOneComptime(t, "import time from std/time\nlet leaked = comptime {\n    let epoch = time.fromUnixMillis(0)\n    time.sleep(time.Duration.millis(1))\n    epoch.elapsed().asMillis()\n}\nprint \"${leaked}\"\n")
	if err == nil || !strings.Contains(err.Error(), "time.sleep") || !strings.Contains(err.Error(), "not available at compile time") {
		t.Fatalf("err = %v, want a `time.sleep is not available at compile time` error", err)
	}
}

// Pure std/time functions only transform a value already held and stay
// usable at compile time.
func TestComptimePureTimeStillWorks(t *testing.T) {
	t.Parallel()
	lit, err := evalOneComptime(t, "import time from std/time\nlet v = comptime {\n    time.fromUnixMillis(1000).unixMillis()\n}\nprint \"${v}\"\n")
	if err != nil {
		t.Fatal(err)
	}
	if lit.Kind != sem.LitInt || lit.Int.Int64() != 1000 {
		t.Fatalf("got %v, want 1000", lit)
	}
}

// alloc.Block.tryNew charges its payload to the sandbox memory budget instead
// of allocating unbounded host memory.
func TestComptimeMemoryLimitCatchesBlockTryNew(t *testing.T) {
	t.Parallel()
	_, err := evalOneComptimeLimited(t, "import alloc from std/alloc\nlet x = comptime {\n    match alloc.Block.tryNew(1048576) {\n        Ok(b) -> b.len()\n        Err(_) -> 999\n    }\n}\nprint \"${x}\"\n", 1024)
	if err == nil || !strings.Contains(err.Error(), "memory limit") {
		t.Fatalf("err = %v, want a memory-budget diagnostic", err)
	}
}

func TestComptimePackedExpansionCarriesSite(t *testing.T) {
	t.Parallel()
	const src = `let x = comptime {
    let a: [u64; 100] = [1; 100]
    let c: [u64; 30] = [3; 30]
    let mut n: u64 = 0
    let s = debug(a)
    if s.len() > 0 {
        n = n + c[0]
    }
    n
}
print "${x}"
`
	_, err := evalOneComptimeLimited(t, src, 4250)
	fail, ok := err.(*vm.ComptimeFailure)
	if !ok || fail.Limit == "" {
		t.Fatalf("err = %#v, want a memory-limit ComptimeFailure", err)
	}
	if fail.Site.File == "" || fail.Site.Line != 5 {
		t.Fatalf("packed expansion failure site = %+v, want the debug call on line 5 (err %v)", fail.Site, err)
	}
}
