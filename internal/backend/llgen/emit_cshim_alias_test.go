package llgen_test

import (
	"strings"
	"testing"

	"kigumi/internal/backend/llgen"
)

// A defined alias of a layout(C) record keeps the record's C ABI everywhere:
// exports go through the by-value shim and extern(C) calls classify the record.
func TestDefinedCRecordAliasKeepsCABI(t *testing.T) {
	t.Parallel()
	src := `
pub type Header layout(C) = {
    pub a u32
    pub b u32
}
pub type MyHeader = Header
extern(C) {
    fn take(h: MyHeader) -> u32
}
export(C) {
    pub fn give(h: MyHeader) -> u32 { h.value.a + h.value.b }
}
fn via(h: MyHeader) -> u32 { unsafe { take(h) } }
fn main() {}
`
	out := llgen.EmitProgram(plannedProgram(t, src), llgen.EmitOptions{})
	for _, want := range []string{
		"struct kg_main_Header {\n    uint32_t f0;\n    uint32_t f1;\n};",
		"kg_byval_",
		"extern uint32_t kg_export_give(const struct kg_main_Header *);",
		"uint32_t give(struct kg_main_Header a0) {",
	} {
		if !strings.Contains(out.CShim, want) {
			t.Errorf("C shim missing %q:\n%s", want, out.CShim)
		}
	}
	if strings.Contains(out.CShim, "void *") {
		t.Errorf("C shim fell back to void* for a defined record type:\n%s", out.CShim)
	}
	if !strings.Contains(out.IR, "@kg_export_give(") || strings.Contains(out.IR, "define i32 @give(") {
		t.Errorf("export of a defined layout(C) record alias did not use the by-value export wrapper:\n%s", out.IR)
	}
}

// Fields and parameters whose types are defined aliases of scalars, records or
// fixed arrays must be spelled with their underlying C type in the generated shim.
func TestCShimUnwrapsDefinedFieldTypes(t *testing.T) {
	t.Parallel()
	src := `
pub type Word = u32
pub type Header layout(C) = {
    pub a Word
    pub b Word
}
pub type MyHeader = Header
pub type Words = [u32; 2]
pub type Fields layout(C) = {
    pub w Word
    pub h MyHeader
    pub arr Words
}
extern(C) {
    fn take(f: Fields, w: Word) -> u32
}
export(C) {
    pub fn give(f: Fields, w: Word) -> u32 { f.w.value + w.value }
}
fn via(f: Fields, w: Word) -> u32 { unsafe { take(f, w) } }
fn main() {}
`
	out := llgen.EmitProgram(plannedProgram(t, src), llgen.EmitOptions{})
	for _, want := range []string{
		"struct kg_main_Header {\n    uint32_t f0;\n    uint32_t f1;\n};",
		"struct kg_main_Fields {\n    uint32_t f0;\n    struct kg_main_Header f1;\n    uint32_t f2[2];\n};",
		"uint32_t give(struct kg_main_Fields a0, uint32_t a1) {",
		"const struct kg_main_Fields *a0, uint32_t a1",
	} {
		if !strings.Contains(out.CShim, want) {
			t.Errorf("C shim missing %q:\n%s", want, out.CShim)
		}
	}
	if strings.Contains(out.CShim, "void *") {
		t.Errorf("C shim fell back to void* for a defined field type:\n%s", out.CShim)
	}
}

// A small counted aggregate passed by value is copied into the callee, which
// owns and drops its copy; the caller must not release the argument again.
func TestReadOnlyCountedByValueIsDroppedOnce(t *testing.T) {
	t.Parallel()
	src := `
fn drop_it(o: String?) {}
fn caller(n: Int) {
    let s = "x ${n}"
    let o = Some(s)
    drop_it(o)
}
fn callerDirect(n: Int) {
    let s = "x ${n}"
    drop_it(Some(s))
}
fn main() -> Void! {}
`
	ir := emitIR(t, src)
	if got := strings.Count(fnBody(t, ir, "main.drop_it"), `@"kg.drop.Option[String]"`); got != 1 {
		t.Errorf("callee should drop its by-value parameter once, got %d:\n%s", got, fnBody(t, ir, "main.drop_it"))
	}
	for _, name := range []string{"main.caller", "main.callerDirect"} {
		body := fnBody(t, ir, name)
		if strings.Contains(body, `call void @"kg.drop.Option[String]"(ptr %l10)`) {
			t.Errorf("%s releases the temporary whose by-value copy the callee drops:\n%s", name, body)
		}
	}
	// The named local keeps its original value, so it has exactly one Option drop;
	// the direct temporary has none in the caller.
	if got := strings.Count(fnBody(t, ir, "main.caller"), `@"kg.drop.Option[String]"`); got != 1 {
		t.Errorf("main.caller should drop only its named Option once, got %d:\n%s", got, fnBody(t, ir, "main.caller"))
	}
	if got := strings.Count(fnBody(t, ir, "main.callerDirect"), `@"kg.drop.Option[String]"`); got != 0 {
		t.Errorf("main.callerDirect should leave the temporary to the callee, got %d drops:\n%s", got, fnBody(t, ir, "main.callerDirect"))
	}
}

func TestAliasedCInt128AsksForTheRuntime(t *testing.T) {
	t.Parallel()
	src := `
pub type Inner layout(C) = {
    pub big: i128
}
pub type Alias = Inner
pub type Outer layout(C) = {
    pub h: Alias
}
extern(C) {
    fn take(o: Outer) -> i128
}
fn via(o: Outer) -> i128 { unsafe { take(o) } }
fn main() {}
`
	out := llgen.EmitProgram(plannedProgram(t, src), llgen.EmitOptions{})
	if !out.Int128 {
		t.Error("a layout(C) record with an aliased i128 field did not ask for the 128-bit runtime")
	}
}
