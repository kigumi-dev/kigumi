package llgen_test

import (
	"strings"
	"testing"
)

func TestPassThroughScalarParamStaysI64AtSinks(t *testing.T) {
	t.Parallel()
	const src = `
export(C, naked) {
    pub fn kg_nk(x: u64) -> u64 {
        asm {
            "mov rax, rdi"
            "ret"
        }
    }
}
static mut cur: u64 = 0
fn toStatic(v: u64) { unsafe { cur = v } }
fn toAsm(v: u64) {
    unsafe {
        asm {
            "nop {r}"
            r: in(reg) v
        }
    }
}
fn toNaked(v: u64) -> u64 { unsafe { kg_nk(v) } }
fn main() {
    toStatic(1)
    toAsm(2)
    let r = toNaked(3)
}
`
	ir := specializedIR(t, src)
	for _, name := range []string{"toStatic", "toAsm", "toNaked"} {
		hdr := "define "
		i := strings.Index(ir, `@"main.`+name+`"(`)
		if i < 0 {
			t.Fatalf("no main.%s in IR:\n%s", name, ir)
		}
		line := ir[strings.LastIndex(ir[:i], hdr) : i+len(`@"main.`+name+`"(`)+12]
		if !strings.Contains(line, "(i64 ") {
			t.Errorf("%s takes a boxed parameter: %s", name, line)
		}
		body := bodyOf(t, ir, line[:strings.Index(line, "(")+1])
		if strings.Contains(body, "@rt_int(") || strings.Contains(body, "@rt_int_val(") {
			t.Errorf("%s boxes or unboxes its scalar:\n%s", name, body)
		}
	}
}
