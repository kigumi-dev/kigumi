package llgen_test

import (
	"strings"
	"testing"
)

// A CValue of a defined Bool/Char must move its value through a slot of the
// type's real C width, not through `ptr` (ARG3-1).
func TestCValueDefinedScalarKeepsItsCWidth(t *testing.T) {
	t.Parallel()
	ir := emitIR(t, `
import ffi from std/ffi

type Flag = Bool
type MyChar = Char

fn choose(a: Bool, b: Char) -> Bool {
    a
}

fn main() {
    let f = ffi.CValue.new[Flag](Flag(true))
    let g: Flag = f.get()
    f.set(&Flag(false))
    let c = ffi.CValue.new[MyChar](MyChar('A'))
    let h: MyChar = c.get()
    let seen = choose(g.value, h.value)
}
`)
	for _, want := range []string{
		"call ptr @calloc(i64 1, i64 1)",
		"call ptr @calloc(i64 1, i64 4)",
		"store i8 ",
		"store i32 ",
		"load i8, ptr ",
		"load i32, ptr ",
	} {
		if !strings.Contains(ir, want) {
			t.Errorf("IR lacks %q, so the defined scalar is not stored at its C width:\n%s", want, ir)
		}
	}
	for _, bad := range []string{"call ptr @rt_cstr(", "call ptr @rt_from_cstr("} {
		if strings.Contains(ir, bad) {
			t.Errorf("a defined Bool/Char still goes through %s:\n%s", bad, ir)
		}
	}
}

// An export(C) narrow integer keeps its full value in the LLVM global even
// when it does not fit in 64 bits (ARG3-5).
func TestExportWideStaticInitializerKeepsFullWidth(t *testing.T) {
	t.Parallel()
	ir := emitIR(t, `
export(C) {
    @linkName("kigumi_mask")
    pub static mask: u128 = 18446744073709551616

    @linkName("kigumi_floor")
    pub static floor: i128 = -170141183460469231731687303715884105728
}

fn main() {
    print "${mask} ${floor}"
}
`)
	for _, want := range []string{
		"@kigumi_mask = global i128 18446744073709551616",
		"@kigumi_floor = global i128 -170141183460469231731687303715884105728",
	} {
		if !strings.Contains(ir, want) {
			t.Errorf("IR lacks %q:\n%s", want, ir)
		}
	}
}

// A store to a non-direct foreign static consumes its argument box, so it
// must release it instead of leaking one object per assignment (ARG3-12).
func TestForeignStaticStoreReleasesItsBox(t *testing.T) {
	t.Parallel()
	ir := emitIR(t, `
import ffi from std/ffi

extern(C) {
    static mut sink: *const u8
}

fn main() {
    unsafe { sink = ffi.null() }
}
`)
	body := fnBody(t, ir, "main.main")
	store := strings.Index(body, "store ptr ")
	if store < 0 {
		t.Fatalf("no store to the foreign static:\n%s", body)
	}
	if !strings.Contains(body[store:], "@rt_release(") {
		t.Errorf("the store does not release the box it consumed:\n%s", body)
	}
}
