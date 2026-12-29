package llgen_test

import (
	"regexp"
	"strings"
	"testing"
)

func TestScalarReturnFromLiteralBodiesIsUnboxed(t *testing.T) {
	t.Parallel()
	const src = `
import mem from std/mem
import {LoadOrder} from std/atomic

const top: u64 = 0x7ffffffff000
static mut ticks: u64 = 0

fn limitConst() -> u64 { top }
fn lit(c: u64) -> u64 {
    match c {
        0 -> 5
        _ -> 7
    }
}
fn five() -> u64 { 5 }
fn retFive() -> u64 { return 5 }
fn varLit() -> u64 {
    let y: u64 = 5
    y
}
fn unsafeStmts() -> u64 {
    unsafe { ticks = 0 }
    0
}
fn atomicTicks() -> u64 { unsafe { mem.atomicLoad(&ticks, LoadOrder.SeqCst) } }
fn main() {
    let a = limitConst() + lit(1) + five() + retFive() + varLit() + unsafeStmts() + atomicTicks()
    if a == 0 { return }
}
`
	ir := specializedIR(t, src)
	for _, name := range []string{"limitConst", "lit", "five", "retFive", "varLit", "unsafeStmts", "atomicTicks"} {
		sym := "main." + name
		if !regexp.MustCompile(`define (\S+ )?i64 @"` + regexp.QuoteMeta(sym) + `"\(`).MatchString(ir) {
			t.Errorf("%s does not return i64", name)
			continue
		}
		body := fnBody(t, ir, sym)
		if strings.Contains(body, "@rt_int(") || strings.Contains(body, "@rt_int_val(") {
			t.Errorf("%s boxes or unboxes its scalar:\n%s", name, body)
		}
	}
	if strings.Contains(fnBody(t, ir, "main.main"), "@rt_int_val(") {
		t.Errorf("main unboxes a scalar result")
	}
}
