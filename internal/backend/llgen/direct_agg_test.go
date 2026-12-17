package llgen_test

import (
	"strings"
	"testing"
)

const directAggSrc = `
type Point = {
    pub x Int
    pub y Int
}

type Box = {
    pub lo Point
    pub hi Point
    pub tight Bool
}

type Named = {
    pub at Point
    pub label String
}

fn mk(x: Int, y: Int) -> Point { Point { x: x, y: y } }

fn area(b: Box) -> Int { (b.hi.x - b.lo.x) * (b.hi.y - b.lo.y) }

fn grow(b: Box, k: Int) -> Box {
    Box { lo: mk(b.lo.x - k, b.lo.y - k), hi: mk(b.hi.x + k, b.hi.y + k), tight: false }
}

fn roundTrip(b: Box, k: Int) -> Int {
    let c = b
    area(grow(c, k)) + area(b)
}

fn swap(p: (Int, Int)) -> (Int, Int) {
    let (x, y) = p
    (y, x)
}

fn named(n: Named) -> Int { n.at.x }

fn main() -> Void! {}
`

func TestDirectAggregateNeverAllocates(t *testing.T) {
	t.Parallel()
	ir := emitIR(t, directAggSrc)
	for _, fn := range []string{`@"main.area"(`, `@"main.grow"(`, `@"main.roundTrip"(`, `@"main.swap"(`} {
		body := bodyOf(t, ir, fn)
		checkNoHeap(t, fn, body)
		for _, bad := range []string{"@rt_copy(", "@rt_retain(", `@"kg.box.`, `@"kg.unbox.`} {
			if strings.Contains(body, bad) {
				t.Errorf("%s crosses the boxed model with %s:\n%s", fn, bad, body)
			}
		}
	}
}

func TestCarrierFieldRecordStaysBoxed(t *testing.T) {
	t.Parallel()
	ir := emitIR(t, directAggSrc)
	if strings.Contains(ir, `%"kg.agg.main.Named"`) {
		t.Error("a record with a String field was laid out as a direct aggregate")
	}
	if !strings.Contains(bodyOf(t, ir, `@"main.named"(`), "@rt_field(") {
		t.Error("the boxed record's field read no longer goes through rt_field")
	}
}

// Two machine words travel in registers; anything larger travels through
// caller storage, so the frame is the only place a big one lives.
func TestDirectAggregateCallingConvention(t *testing.T) {
	t.Parallel()
	ir := emitIR(t, directAggSrc)
	if !strings.Contains(ir, `define %"kg.agg.main.Point" @"main.mk"(`) {
		t.Error("a 16-byte result is not returned in registers")
	}
	if !strings.Contains(ir, `define void @"main.grow"(ptr %sret, ptr %p0, i64 %p1)`) {
		t.Error("a result over the by-value threshold is not returned through caller storage")
	}
	if !strings.Contains(ir, `define %"kg.agg.Tuple2[Int,Int]" @"main.swap"(%"kg.agg.Tuple2[Int,Int]" %p0)`) {
		t.Error("a small tuple is not passed and returned in registers")
	}
	if !strings.Contains(ir, `%"kg.agg.main.Box" = type { %"kg.agg.main.Point", %"kg.agg.main.Point", i1 }`) {
		t.Error("the nested aggregate layout is not the explicit struct type")
	}
}

// A direct value reaching a carrier slot is one named call, not a silent fallback.
func TestDirectAggregateBoxesExplicitlyAtCarriers(t *testing.T) {
	t.Parallel()
	ir := emitIR(t, `
type Point = {
    pub x Int
    pub y Int
}

fn stash(x: Int) -> Array[Point] {
    Array.of(Point { x: x, y: x })
}

fn main() -> Void! {}
`)
	body := bodyOf(t, ir, `@"main.stash"(`)
	if !strings.Contains(body, `call ptr @"kg.box.main.Point"(`) {
		t.Errorf("storing a direct aggregate into an Array does not go through the boxing helper:\n%s", body)
	}
}

const lentReceiverSrc = `
type Point = {
    pub x Int
    pub y Int
}

fn Point.combine(self, other: Point) -> Int { self.x + other.x }

fn touch(n: Int) -> Int {
    let p = Point { x: n, y: n + 1 }
    p.y + p.combine(Point { x: n + 2, y: n + 3 })
}

fn main() -> Void! {
    print "${touch(1)}"
}
`

// A plain `self` is a value the callee may hold as a copy, so the direct
// signature covers it like any other by-value parameter.
func TestPlainReceiverCrossesNothing(t *testing.T) {
	t.Parallel()
	ir := emitIR(t, lentReceiverSrc)
	want := `@"main.Point.combine"(%"kg.agg.main.Point" %p0, %"kg.agg.main.Point" %p1)`
	if !strings.Contains(ir, want) {
		t.Fatalf("the receiver is not carried as a value:\n%s", ir)
	}
	body := bodyOf(t, ir, `@"main.touch"(`)
	for _, call := range []string{`@"kg.box.main.Point"`, "@rt_record"} {
		if strings.Contains(body, call) {
			t.Errorf("a call that crosses nothing still reaches %s:\n%s", call, body)
		}
	}
}

const directAdtIRSrc = `
type Point = {
    pub x Int
    pub y Int
}

fn find(n: Int) -> Point? {
    if n > 0 { Some(Point { x: n, y: n + 1 }) } else { None }
}

fn readBack(n: Int) -> Int {
    match find(n) {
        Some(p) -> p.x + p.y
        None -> 0
    }
}

fn stash(n: Int) -> Array[Point?] {
    Array.of(find(n))
}

fn main() -> Void! {
    print "${readBack(1)}"
}
`

func TestDirectAdtBuildsAndMatchesInline(t *testing.T) {
	t.Parallel()
	ir := emitIR(t, directAdtIRSrc)
	if !strings.Contains(ir, `%"kg.adt.Option[main.Point]" = type { i32, [2 x i64] }`) {
		t.Fatalf("no inline type for an Option of a direct record:\n%s", ir)
	}
	for _, fn := range []string{`@"main.find"(`, `@"main.readBack"(`} {
		body := bodyOf(t, ir, fn)
		for _, call := range []string{"@rt_variant(", "@rt_nullary(", "@rt_record(", "@rt_payload(", "@rt_isvariant(", "@calloc(", "@malloc(", `@"kg.box.`} {
			if strings.Contains(body, call) {
				t.Errorf("%s still reaches %s:\n%s", fn, call, body)
			}
		}
	}
}

// 24 bytes outgrows the by-value window, so the result travels through caller storage like a record of that size.
func TestDirectAdtFollowsTheSizeThreshold(t *testing.T) {
	t.Parallel()
	ir := emitIR(t, directAdtIRSrc)
	if !strings.Contains(ir, `define void @"main.find"(ptr %sret, i64 %p0)`) {
		t.Errorf("an ADT over the by-value size is not returned through caller storage:\n%s", ir)
	}
}

func TestDirectAdtCrossesIntoAnArray(t *testing.T) {
	t.Parallel()
	body := bodyOf(t, emitIR(t, directAdtIRSrc), `@"main.stash"(`)
	if !strings.Contains(body, `call ptr @"kg.box.Option[main.Point]"(`) {
		t.Errorf("storing an inline ADT into an Array does not go through the boxing helper:\n%s", body)
	}
}
