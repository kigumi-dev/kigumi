package llgen_test

import (
	"strings"
	"testing"

	"kigumi/internal/backend/llgen"
)

func TestLibraryEmitUsesInitEntryAndHidesInternals(t *testing.T) {
	t.Parallel()
	prog := plannedProgram(t, `
fn helper(n: Int) -> Int { n + 1 }

export(C) {
    pub fn poke(n: Int) -> Int { helper(n) }
}
`)
	out := llgen.EmitProgram(prog, llgen.EmitOptions{Library: true})
	ir := out.IR
	if strings.Contains(ir, "define i32 @main(") {
		t.Errorf("library IR must not define C main:\n%s", ir)
	}
	if !strings.Contains(ir, "define i32 @kigumi_main(") {
		t.Errorf("library IR must define kigumi_main:\n%s", ir)
	}
	if !strings.Contains(ir, "define internal void @kg_init_once(") {
		t.Errorf("library IR must define kg_init_once:\n%s", ir)
	}
	if !strings.Contains(ir, "define i64 @poke(") {
		t.Errorf("library IR must define the export(C) symbol with default visibility:\n%s", ir)
	}
	if !strings.Contains(ir, "define hidden i64 @") {
		t.Errorf("library IR must hide internal Kigumi functions:\n%s", ir)
	}
	if !strings.Contains(ir, "@kg_init_once(i32 0, ptr null)") {
		t.Errorf("export(C) wrapper must guard lazy init:\n%s", ir)
	}
}

func TestLibraryByValueExportKeepsPublicCWrapper(t *testing.T) {
	t.Parallel()
	prog := plannedProgram(t, `
pub type Header layout(C) = {
    pub a u32
}
export(C) {
    pub fn give(h: Header) -> u32 { 1 }
}
`)
	out := llgen.EmitProgram(prog, llgen.EmitOptions{Library: true})
	want := `__attribute__((visibility("default"))) uint32_t give(struct kg_main_Header a0)`
	if !strings.Contains(out.CShim, want) {
		t.Errorf("by-value export wrapper must stay public in the C shim:\n%s", out.CShim)
	}
}
