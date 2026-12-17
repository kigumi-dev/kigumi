package llgen_test

import (
	"strings"
	"testing"

	"kigumi/internal/backend/llgen"
)

const visibilitySrc = `
fn helper(n: Int) -> Int { n + 1 }

export(C) {
    pub fn kg_visible(n: i32) -> i32 { n + 1 }
}

export(C) static kg_table: i32 = 7

print "${helper(1)}"
`

func TestArchiveHidesEverythingButItsPublicSymbols(t *testing.T) {
	t.Parallel()
	prog := plannedProgram(t, visibilitySrc)
	ir := llgen.EmitWith(prog, llgen.EmitOptions{Freestanding: true})
	for _, l := range strings.Split(ir, "\n") {
		isDef := strings.HasPrefix(l, "define ") || (strings.HasPrefix(l, "@") && strings.Contains(l, " = ") && !strings.Contains(l, " = external "))
		if !isDef {
			continue
		}
		public := strings.Contains(l, "@kg_visible(") || strings.Contains(l, "@kg_table =") || strings.Contains(l, "@kigumi_main(") || strings.Contains(l, "@rt_sys_")
		hidden := strings.Contains(l, " hidden ") || strings.Contains(l, " internal ") || strings.Contains(l, " private ")
		switch {
		case public && strings.Contains(l, " hidden "):
			t.Errorf("a public symbol is hidden: %s", l)
		case !public && !hidden && !strings.Contains(l, "@llvm."):
			t.Errorf("an internal definition stays visible: %s", l)
		}
	}
	if !strings.Contains(ir, "@kg_visible(") || !strings.Contains(ir, "@kg_init_once") && !strings.Contains(ir, "@kg_init_immortals") {
		t.Errorf("the archive lost its symbols:\n%s", ir)
	}
}

func TestHostedExecutableKeepsDefaultVisibility(t *testing.T) {
	t.Parallel()
	ir := emitIR(t, visibilitySrc)
	if strings.Contains(ir, "define hidden") {
		t.Errorf("a hosted executable must not hide definitions:\n%s", ir)
	}
}
