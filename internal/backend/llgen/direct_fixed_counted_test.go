package llgen_test

import (
	"strings"
	"testing"
)

const countedFixedSrc = `
fn pick(a: [String; 3], i: usize) -> String { a[i] }

fn swap(mut a: [String; 3], s: String) -> [String; 3] {
    a[1] = s
    a
}

fn big() -> Int {
    let mut a = [1; 4096]
    a[7] = 2
    a[7]
}

fn main() -> Void! {}
`

func TestCountedFixedArrayKeepsItsReferencesInline(t *testing.T) {
	t.Parallel()
	ir := emitIR(t, countedFixedSrc)
	if !strings.Contains(ir, `%"kg.arr.std/prelude.FixedArray[String,3]" = type { [3 x i64] }`) {
		t.Fatalf("[String; 3] is not an inline array of references:\n%s", ir)
	}
	pick := fnBody(t, ir, "main.pick")
	if strings.Contains(pick, "@rt_index(") || !strings.Contains(pick, "@rt_retain(") {
		t.Errorf("an element read retains the slot in place:\n%s", pick)
	}
	swap := fnBody(t, ir, "main.swap")
	if !strings.Contains(swap, "@rt_release(") || strings.Contains(swap, "@rt_setindex(") {
		t.Errorf("a store releases the old reference in place:\n%s", swap)
	}
	if !strings.Contains(ir, `define internal void @"kg.drop.std/prelude.FixedArray[String,3]"(`) {
		t.Errorf("a counted array drops its elements through a helper")
	}
}

func TestLargeFrameProbesTheStack(t *testing.T) {
	t.Parallel()
	ir := emitIR(t, countedFixedSrc)
	if !strings.Contains(ir, `define i64 @"main.big"() "probe-stack"="inline-asm" {`) {
		t.Errorf("a function with a 32 KiB local must probe its frame")
	}
	if strings.Contains(ir, `define ptr @"main.main"() "probe-stack"`) {
		t.Errorf("a small frame needs no probes")
	}
}
