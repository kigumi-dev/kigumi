package llgen_test

import (
	"regexp"
	"strings"
	"testing"

	"kigumi/internal/backend/llgen"
	"kigumi/internal/compiler/mir"
	mirbuild "kigumi/internal/compiler/mir/build"
	opdef "kigumi/internal/compiler/mir/ops"
	mirplan "kigumi/internal/compiler/mir/plan"
	"kigumi/internal/compiler/sem"
	"kigumi/internal/compiler/syntax"
	"kigumi/internal/devkit/semfixture"
	"kigumi/internal/lang/token"
	"kigumi/internal/toolchain/contract/schema"
)

func emitIR(t *testing.T, src string) string {
	t.Helper()
	return llgen.Emit(plannedProgram(t, src))
}

func plannedProgram(t *testing.T, src string) *mir.Program {
	t.Helper()
	main := &sem.Package{Path: "main"}
	main.Entry = syntax.Parse(token.NewFile("main/main.kg", []byte(src)))
	main.Files = []*syntax.Tree{main.Entry}
	res := sem.CheckWith(&sem.Module{Packages: append(semfixture.LoadStd(t, "../../../std"), main), IsrContracts: opdef.IsrContracts}, schema.GenerateDerive)
	if res.HasErrors() {
		t.Fatalf("check errors:\n%s", res.Render())
	}
	prog := mirbuild.Program(res)
	if err := mirplan.Apply(prog, mirplan.Transform{Name: "plan-rc", Run: mirplan.RC}, mirplan.Transform{Name: "plan-direct", Run: mirplan.PlanDirect}); err != nil {
		t.Fatal(err)
	}
	return prog
}

func bodyOf(t *testing.T, ir, header string) string {
	t.Helper()
	start := strings.Index(ir, header)
	if start < 0 {
		t.Fatalf("no %s in IR:\n%s", header, ir)
	}
	end := strings.Index(ir[start:], "\n}\n")
	if end < 0 {
		t.Fatalf("%s is not closed:\n%s", header, ir)
	}
	return ir[start : start+end]
}

// fnBody finds sym's definition whatever its native return type.
func fnBody(t *testing.T, ir, sym string) string {
	t.Helper()
	m := regexp.MustCompile(`define \S+ @"` + regexp.QuoteMeta(sym) + `"\(`).FindString(ir)
	if m == "" {
		t.Fatalf("no definition of %s in IR:\n%s", sym, ir)
	}
	return bodyOf(t, ir, m)
}

func checkNoHeap(t *testing.T, what, body string) {
	t.Helper()
	for _, bad := range []string{"@calloc", "@malloc", "@rt_record(", "@rt_variant(", "@rt_array(", "@rt_closure(", "@rt_closure_async(", "@rt_cell(", "@rt_box("} {
		if strings.Contains(body, bad) {
			t.Errorf("%s calls %s, which allocates:\n%s", what, bad, body)
		}
	}
}

func TestNullaryVariantBuildsWithoutAllocating(t *testing.T) {
	t.Parallel()
	ir := emitIR(t, `
type Color = Red | Green | Tinted(name: String)

fn pick(n: Int) -> Color {
    if n == 0 { Red } else { Green }
}

fn nothing() -> String? {
    None
}

fn main() -> Void! {}
`)
	pick := `define ptr @"main.pick"(`
	body := bodyOf(t, ir, pick)
	checkNoHeap(t, pick, body)
	if !strings.Contains(body, "@rt_nullary(") {
		t.Errorf("%s does not build its variant through rt_nullary:\n%s", pick, body)
	}
	nothing := `define %"kg.adt.Option[String]" @"main.nothing"(`
	checkNoHeap(t, nothing, bodyOf(t, ir, nothing))
}

func TestCaptureFreeFunctionValueBuildsWithoutAllocating(t *testing.T) {
	t.Parallel()
	ir := emitIR(t, `
fn twice(x: Int) -> Int { x + x }

fn apply(f: fn(Int) -> Int) -> Int { f(1) }

fn named() -> Int { apply(twice) }

fn lambda() -> Int { apply((x: Int) => x + 1) }

fn main() -> Void! {}
`)
	for _, fn := range []string{"main.named", "main.lambda"} {
		body := fnBody(t, ir, fn)
		checkNoHeap(t, fn, body)
		if !strings.Contains(body, `$adapter.fnitem"`) {
			t.Errorf("%s does not take its function value from a reserved immortal slot:\n%s", fn, body)
		}
	}
	if !strings.Contains(ir, `@"main.twice$adapter.fnitem" = internal global [64 x i8] zeroinitializer`) {
		t.Errorf("no reserved slot for the `twice` function value:\n%s", ir)
	}
}

// An interrupt handler may construct any immortal, so every one of them is
// filled before the entry runs rather than at its first construction.
func TestImmortalsBuiltBeforeEntry(t *testing.T) {
	t.Parallel()
	ir := emitIR(t, `
fn twice(x: Int) -> Int { x + x }

fn apply(f: fn(Int) -> Int) -> Int { f(1) }

fn main() -> Void! {
    print "${apply(twice)}"
}
`)
	init := bodyOf(t, ir, "define void @kg_init_immortals() {")
	for _, want := range []string{
		"call void @rt_init_nullary(i32 ",
		`call void @rt_fnitem_init(ptr @"main.twice$adapter.fnitem", ptr @"main.twice$adapter", i32 0)`,
	} {
		if !strings.Contains(init, want) {
			t.Errorf("kg_init_immortals does not emit %q:\n%s", want, init)
		}
	}
	body := bodyOf(t, ir, "define i32 @main(")
	immortals, init0, statics := strings.Index(body, "@kg_init_immortals()"), strings.Index(body, "@rt_init("), strings.Index(body, "@kg_init_statics()")
	if immortals < 0 || immortals > init0 || init0 > statics {
		t.Errorf("main must fill the immortals before anything can read them:\n%s", body)
	}
}

// The runtime must not build an immortal at its first construction: a
// handler can preempt the constructor between the sentinel and the payload.
func TestRuntimeBuildsNoImmortalOnFirstUse(t *testing.T) {
	t.Parallel()
	src := []byte(llgen.RuntimeSource())
	for _, header := range []string{"val rt_nullary(rt_vdesc* d) {", "void rt_fnitem_init(void* slot, adapter_fn fn, int async) {"} {
		if body := cBody(t, string(src), header); strings.Contains(body, "rc ==") {
			t.Errorf("%s tests the sentinel it writes:\n%s", header, body)
		}
	}
	if !strings.Contains(string(src), "void rt_init_nullary(int ntypes, rt_type** types) {") {
		t.Error("rt_core.c no longer fills the payload-free variants up front")
	}
}

func cBody(t *testing.T, src, header string) string {
	t.Helper()
	start := strings.Index(src, header)
	if start < 0 {
		t.Fatalf("rt_core.c has no %s", header)
	}
	end := strings.Index(src[start:], "\n}\n")
	if end < 0 {
		t.Fatalf("%s is not closed", header)
	}
	return src[start : start+end]
}

func TestErasedClosureBoxesAtTheCrossing(t *testing.T) {
	t.Parallel()
	ir := emitIR(t, `
fn apply(f: fn(Int) -> Int) -> Int { f(1) }

fn capturing(n: Int) -> Int { apply((x: Int) => x + n) }

fn main() -> Void! {}
`)
	body := fnBody(t, ir, "main.capturing")
	if strings.Contains(body, "@rt_closure(") || !strings.Contains(body, `@"kg.box.main.capturing.closure1"(`) {
		t.Errorf("the closure must be built inline and boxed only at the crossing:\n%s", body)
	}
	helper := bodyOf(t, ir, `define internal ptr @"kg.box.main.capturing.closure1"(`)
	if !strings.Contains(helper, `@rt_closure(ptr @"main.capturing.closure1$adapter"`) {
		t.Errorf("the box helper must build the closure object over the adapter:\n%s", helper)
	}
}

// `self = Dot` writes the caller's storage through the receiver cell, not
// the Dot it was handed, so that type's variants still share one immortal.
func TestWholeSelfAssignKeepsVariantsShared(t *testing.T) {
	t.Parallel()
	ir := emitIR(t, `
type Shape = Circle(label: String) | Dot

fn Shape.clear(mut self) { self = Dot }

fn blank() -> Shape { Dot }

fn main() -> Void! {}
`)
	body := bodyOf(t, ir, `define ptr @"main.blank"(`)
	checkNoHeap(t, "main.blank", body)
	if !strings.Contains(body, "@rt_nullary(") {
		t.Errorf("a payload-free variant must share the immortal:\n%s", body)
	}
	clear := bodyOf(t, ir, `define ptr @"main.Shape.clear"(`)
	if !strings.Contains(clear, "@rt_cellset(") {
		t.Errorf("`self = Dot` must store through the receiver cell:\n%s", clear)
	}
}
