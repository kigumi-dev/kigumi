package llgen_test

import (
	"strings"
	"testing"
)

const fixedWorkSrc = `
fn work(seed: Int) -> Int {
    let mut fa = [seed; 4]
    fa[1] = fa[0] + 10
    let _ = fa.withMut(2, (v: &mut Int) => { *v = v * 3 })
    let mut sum = 0
    for x in fa {
        sum = sum + x
    }
    sum + (fa.len().toInt() || 0) + (fa.get(9) || 0)
}

fn sum3(a: [Int; 3]) -> Int { a[0] + a[1] + a[2] }

fn total[T: Copy, const N: usize](a: [T; N]) -> usize { a.len() }

fn crossing() -> usize {
    let a = [1; 3]
    total(a) + (sum3(a).toUsize() || 0)
}

fn main() -> Void! {}
`

func TestFixedArrayRunsInPlace(t *testing.T) {
	t.Parallel()
	ir := emitIR(t, fixedWorkSrc)
	if !strings.Contains(ir, `%"kg.arr.std/prelude.FixedArray[Int,4]" = type { [4 x i64] }`) {
		t.Fatalf("[Int; 4] is not an inline array:\n%s", ir)
	}
	body := fnBody(t, ir, "main.work")
	checkNoHeap(t, "main.work", body)
	for _, bad := range []string{"@rt_index(", "@rt_setindex(", "@rt_builtin(", `@"kg.box.`, `@"kg.unbox.`, `@"std/prelude.FixedArray`} {
		if strings.Contains(body, bad) {
			t.Errorf("main.work calls %s:\n%s", bad, body)
		}
	}
	if !strings.Contains(body, "icmp uge i64") || !strings.Contains(body, "@rt_panic_index(") {
		t.Errorf("an index past the end must trap in place:\n%s", body)
	}
}

const fixedWriteSrc = `
fn bump(mut a: [Int; 3]) -> Int {
    a[0] = a[0] + 1
    a[0]
}

fn keep(a: [Int; 3]) -> Int { a[0] }

fn twice() -> Int {
    let a = [1; 3]
    bump(a) + bump(a) + keep(a)
}

fn main() -> Void! {}
`

func TestFixedArrayParameterCopiesInOnlyToWrite(t *testing.T) {
	t.Parallel()
	ir := emitIR(t, fixedWriteSrc)
	bump := bodyOf(t, ir, `define i64 @"main.bump"(ptr %p0)`)
	if !strings.Contains(bump, "@llvm.memcpy.p0.p0.i64(ptr %l0, ptr %p0,") {
		t.Errorf("bump writes its array, so it copies it in first:\n%s", bump)
	}
	keep := bodyOf(t, ir, `define i64 @"main.keep"(ptr %p0)`)
	if !strings.Contains(keep, "%l0 = getelementptr i8, ptr %p0, i64 0") {
		t.Errorf("keep only reads its array:\n%s", keep)
	}
	twice := fnBody(t, ir, "main.twice")
	for _, want := range []string{`@"main.bump"(ptr %l3)`, `@"main.keep"(ptr %l3)`} {
		if !strings.Contains(twice, want) {
			t.Errorf("a call that takes the array by pointer reads the variable itself, want %s:\n%s", want, twice)
		}
	}
}

func TestFixedArrayCrossesIntoAGenericBody(t *testing.T) {
	t.Parallel()
	ir := emitIR(t, fixedWorkSrc)
	sum3 := bodyOf(t, ir, `define i64 @"main.sum3"(ptr %p0)`)
	if !strings.Contains(sum3, "%l0 = getelementptr i8, ptr %p0, i64 0") || strings.Contains(sum3, "@llvm.memcpy") || strings.Contains(sum3, "@rt_index(") {
		t.Errorf("sum3 only reads its array, so it works on the caller's storage:\n%s", sum3)
	}
	body := fnBody(t, ir, "main.crossing")
	if strings.Count(body, `@"kg.box.std/prelude.FixedArray[Int,3]"(`) != 1 {
		t.Errorf("want one box at the generic call:\n%s", body)
	}
	helper := bodyOf(t, ir, `define internal ptr @"kg.box.std/prelude.FixedArray[Int,3]"(`)
	for _, want := range []string{`@rt_fixed_raw(ptr @"kg.felem.std/prelude.FixedArray[Int,3]", i64 3)`, "@rt_fixed_data(", "@llvm.memcpy.p0.p0.i64("} {
		if !strings.Contains(helper, want) {
			t.Errorf("the val form is one raw object filled by a copy, no %s:\n%s", want, helper)
		}
	}
	for _, bad := range []string{"@rt_array(", "@rt_array_push(", "@rt_int(", "icmp ult"} {
		if strings.Contains(helper, bad) {
			t.Errorf("boxing a direct array must not build elements one by one, found %s:\n%s", bad, helper)
		}
	}
}

func TestFixedArrayDescriptorBoxesAndStoresOneSlot(t *testing.T) {
	t.Parallel()
	ir := emitIR(t, fixedWorkSrc)
	desc := `@"kg.felem.std/prelude.FixedArray[Int,3]" = internal constant { i32, ptr, ptr } { i32 8, ptr @"kg.felem.box.std/prelude.FixedArray[Int,3]", ptr @"kg.felem.store.std/prelude.FixedArray[Int,3]" }`
	if !strings.Contains(ir, desc) {
		t.Errorf("no element descriptor %s:\n%s", desc, ir)
	}
	box := bodyOf(t, ir, `define internal ptr @"kg.felem.box.std/prelude.FixedArray[Int,3]"(`)
	if !strings.Contains(box, "@rt_int(") {
		t.Errorf("the descriptor's box must make one Int:\n%s", box)
	}
	store := bodyOf(t, ir, `define internal void @"kg.felem.store.std/prelude.FixedArray[Int,3]"(`)
	if !strings.Contains(store, "@rt_int_val(") || !strings.Contains(store, "@rt_release(") {
		t.Errorf("the descriptor's store must read the Int and consume its box:\n%s", store)
	}
}

func TestFixedArrayUnboxCopiesRawPayloadOrReadsElements(t *testing.T) {
	t.Parallel()
	ir := emitIR(t, fixedWorkSrc)
	unbox := bodyOf(t, ir, `define internal void @"kg.unbox.std/prelude.FixedArray[Int,3]"(`)
	for _, want := range []string{"@rt_fixed_data(ptr %b)", "@llvm.memcpy.p0.p0.i64(ptr %d, ptr %raw", "@rt_fixed_at(ptr %b"} {
		if !strings.Contains(unbox, want) {
			t.Errorf("unbox lacks %s:\n%s", want, unbox)
		}
	}
}

const fixedProtoSrc = `
type Cell = {
    pub a Int
    pub b Bool
}

type Grid = {
    pub tag u8
    pub cells [Cell; 3]
}

fn same(g: Grid, h: Grid) -> Bool { g == h && hash(&g) == hash(&h) }

fn main() -> Void! {
    let g = Grid { tag: 1, cells: [Cell { a: 1, b: true }; 3] }
    if same(g, g) {}
}
`

func TestFixedArrayFieldComparesAndHashesInPlace(t *testing.T) {
	t.Parallel()
	ir := specializedIR(t, fixedProtoSrc)
	body := fnBody(t, ir, "main.same")
	checkNoHeap(t, "main.same", body)
	for _, bad := range []string{`@"kg.box.`, "@rt_builtin(", "@rt_binop(", "@rt_std_id(", `@"main.Grid.equals"`} {
		if strings.Contains(body, bad) {
			t.Errorf("main.same calls %s:\n%s", bad, body)
		}
	}
	for _, want := range []string{`call i1 @"kg.eq.main.Grid"(`, `call i64 @"kg.hash.main.Grid"(`, `define internal i1 @"kg.eq.std/prelude.FixedArray[main.Cell,3]"(ptr %a, ptr %b)`, `define internal i64 @"kg.hash.std/prelude.FixedArray[main.Cell,3]"(ptr %a)`} {
		if !strings.Contains(ir, want) {
			t.Errorf("no %s:\n%s", want, ir)
		}
	}
}
