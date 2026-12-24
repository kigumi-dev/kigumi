package llgen_test

import (
	"strings"
	"testing"
)

const primSrc = `
fn narrow(n: Int) -> u16? {
    n.toU16()
}

fn widen(n: u8) -> Int {
    n.toInt() + 1
}

fn byteAt(data: Bytes, i: usize) -> u8 {
    data.get(i) || 0
}

fn pick(xs: &Array[Int], i: usize) -> Int? {
    xs.get(i)
}

fn spin(a: u32, b: u32) -> u32 {
    a.wrappingAdd(b).rotateLeft(b)
}

fn size(s: String) -> usize {
    s.len()
}

fn word(b: &ByteBuffer, i: usize) -> u64 {
    b.getU64(i)
}

fn store(b: &mut ByteBuffer, i: usize, v: u64) {
    b.setU64(i, v)
}

fn high(a: u64, b: u64) -> u64 {
    a.mulHigh(b)
}

fn main() -> Void! {}
`

func TestPrimitiveResultsComeBackWithoutABox(t *testing.T) {
	t.Parallel()
	ir := emitIR(t, primSrc)
	cases := []struct{ fn, call string }{
		{"main.narrow", "icmp ule i64"},
		{"main.widen", "@llvm.sadd.with.overflow.i64("},
		{"main.byteAt", "@rt_d_bytes_get("},
		{"main.pick", "@rt_d_array_get("},
		{"main.size", "@rt_d_len("},
		{"main.spin", "@llvm.fshl.i32("},
		{"main.word", "@rt_d_buf_get_word("},
		{"main.store", "@rt_d_buf_set_word("},
		{"main.high", "mul i128"},
	}
	for _, c := range cases {
		body := bodyOf(t, ir, `@"`+c.fn+`"(`)
		if !strings.Contains(body, c.call) {
			t.Errorf("%s does not call %s:\n%s", c.fn, c.call, body)
		}
		for _, bad := range []string{"@rt_std_id(", "@rt_convert(", `@"kg.unbox.`} {
			if strings.Contains(body, bad) {
				t.Errorf("%s still goes through %s:\n%s", c.fn, bad, body)
			}
		}
	}
}

func TestPrimitiveWithAnyOtherResultKeepsTheBoxedCall(t *testing.T) {
	t.Parallel()
	ir := emitIR(t, `
fn names(xs: &Array[String], i: usize) -> String? {
    xs.get(i)
}

fn main() -> Void! {}
`)
	body := bodyOf(t, ir, `@"main.names"(`)
	if strings.Contains(body, "@rt_d_") || !strings.Contains(body, "@rt_std_id(") {
		t.Errorf("an Option of a String must stay on the boxed call:\n%s", body)
	}
}

// Every Map lookup reads the hash seed, so the read must not box the random u64.
func TestMapSeedComesBackWithoutABox(t *testing.T) {
	t.Parallel()
	ir := emitIR(t, `
import map from std/map

fn main() {
    if map.tryEmpty[Int, Int]() is Ok(m) {
        let _ = m.contains(&1)
    }
}
`)
	body := bodyOf(t, ir, `@"std/map.startSlot"(`)
	if !strings.Contains(body, "@rt_d_map_seed(") || strings.Contains(body, "@rt_std_id(") || strings.Contains(body, "@rt_int(") {
		t.Errorf("startSlot boxes the seed:\n%s", body)
	}
}

// Block.len and Args.len return an unbounded Int, so a boxed call would reach the allocator under the strict profiles.
func TestBlockAndArgsLenComeBackWithoutABox(t *testing.T) {
	t.Parallel()
	ir := emitIR(t, `
import alloc from std/alloc
import os from std/os

fn blockLen(b: &alloc.Block) -> usize {
    b.len()
}

fn argsLen(a: &os.Args) -> usize {
    a.len()
}

fn main() {
    let _ = argsLen(&host.args())
}
`)
	for fn, direct := range map[string]string{`@"main.blockLen"(`: "@rt_d_block_len(", `@"main.argsLen"(`: "@rt_d_args_len("} {
		body := bodyOf(t, ir, fn)
		if !strings.Contains(body, direct) || strings.Contains(body, "@rt_std_id(") || strings.Contains(body, "@rt_int(") {
			t.Errorf("%s boxes its result:\n%s", fn, body)
		}
	}
}
