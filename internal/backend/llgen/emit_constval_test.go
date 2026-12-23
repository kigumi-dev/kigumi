package llgen_test

import (
	"regexp"
	"strings"
	"testing"

	"kigumi/internal/backend/llgen"
	opdef "kigumi/internal/compiler/mir/ops"
)

func TestFixedPayloadVariantBuildsWithoutAllocating(t *testing.T) {
	t.Parallel()
	ir := emitIR(t, `
type Tag = Lit(name: String) | Plain

type Pick = Good(t: Tag) | Bad(n: Int)

fn pick(bad: Bool) -> Pick {
    if bad {
        return Bad(7)
    }
    Good(Plain)
}

fn main() -> Void! {}
`)
	body := bodyOf(t, ir, `define ptr @"main.pick"(`)
	checkNoHeap(t, "main.pick", body)
	if n := strings.Count(body, `@".constval.`); n < 2 {
		t.Errorf("want both variants from a shared slot, found %d:\n%s", n, body)
	}
	init := bodyOf(t, ir, "define void @kg_init_immortals() {")
	if !strings.Contains(init, "@rt_const_variant(") {
		t.Errorf("kg_init_immortals does not fill the shared variants:\n%s", init)
	}
	if !strings.Contains(ir, `.payload" = internal global [1 x ptr] zeroinitializer`) {
		t.Error("no payload storage reserved beside a shared variant")
	}
}

func TestUnitTailOkBuildsInline(t *testing.T) {
	t.Parallel()
	ir := emitIR(t, `
fn side(n: Int) {}

fn wrap(n: Int) -> Result[Void, AllocError] {
    side(n)
}

fn main() -> Void! {}
`)
	body := bodyOf(t, ir, `define %"kg.adt.Result[Void,std/prelude.AllocError]" @"main.wrap"(`)
	checkNoHeap(t, "main.wrap", body)
	if strings.Contains(body, `@".constval.`) {
		t.Errorf("an inline result must not read a shared slot:\n%s", body)
	}
}

func TestAllocErrorBuildsInline(t *testing.T) {
	t.Parallel()
	ir := emitIR(t, `
fn fails(bad: Bool) -> Result[Void, AllocError] {
    if bad {
        return Err(AllocError.OutOfMemory)
    }
}

fn main() -> Void! {}
`)
	body := bodyOf(t, ir, `define %"kg.adt.Result[Void,std/prelude.AllocError]" @"main.fails"(`)
	checkNoHeap(t, "main.fails", body)
	if strings.Contains(body, "@rt_nullary(") || strings.Contains(body, `@".constval.`) {
		t.Errorf("an inline AllocError must not come from an immortal:\n%s", body)
	}
}

func TestFixedPayloadSharedWithoutOptionTake(t *testing.T) {
	t.Parallel()
	ir := emitIR(t, `
type Mark = Cold | Named(s: String)

fn here() -> Option[Mark] { Some(Cold) }

fn main() -> Void! {}
`)
	body := bodyOf(t, ir, `define %"kg.adt.Option[main.Mark]" @"main.here"(`)
	checkNoHeap(t, "main.here", body)
}

// take() empties the receiver through its write-back cell, so a program that calls it still builds its Some in the frame.
func TestOptionTakeSharesSome(t *testing.T) {
	t.Parallel()
	ir := emitIR(t, `
type Mark = Cold | Named(s: String)

fn here() -> Option[Mark] { Some(Cold) }

fn main() -> Void! {
    let mut o = here()
    _ = o.take()
}
`)
	body := bodyOf(t, ir, `define %"kg.adt.Option[main.Mark]" @"main.here"(`)
	checkNoHeap(t, "main.here", body)
}

var varRewrite = regexp.MustCompile(`(?m)^\s*(a[0-9]->u\.var\.[a-z]+ = [^;]*;)`)

// Sharing one value per construction site is only sound while no runtime
// op rewrites a variant in place.
func TestVariantRewriteInventory(t *testing.T) {
	t.Parallel()
	src := []byte(llgen.RuntimeSource())
	var got []string
	for _, m := range varRewrite.FindAllStringSubmatch(string(src), -1) {
		got = append(got, m[1])
	}
	if len(got) > 0 {
		t.Errorf("rt_core.c rewrites variants in place at:\n%s", strings.Join(got, "\n"))
	}
	if _, ok := opdef.StdOpIdOf("OPTION_TAKE"); !ok {
		t.Error("the registry no longer names OPTION_TAKE")
	}
}

// A closure call used to build a heap array for its arguments, which made
// calling one in an ISR handler or an allocation-free body allocate unseen.
func TestInvokeBuildsNoArgumentArray(t *testing.T) {
	t.Parallel()
	src := []byte(llgen.RuntimeSource())
	body := cBody(t, string(src), "val rt_invoke(adapter_fn fn, val env, int n, val* args) {")
	if strings.Contains(body, "rt_array(") {
		t.Errorf("invoke still allocates the argument array:\n%s", body)
	}
}

// Reporting a failed allocation must not need one, and must not race a
// handler that preempted a first-use initializer.
func TestAllocErrorBuiltInRtInit(t *testing.T) {
	t.Parallel()
	src := []byte(llgen.RuntimeSource())
	if body := cBody(t, string(src), "static val alloc_error(void) {"); strings.Contains(body, "ready") {
		t.Errorf("alloc_error still builds its value on first use:\n%s", body)
	}
	if body := cBody(t, string(src), "void rt_init(int argc, char** argv, int ntypes, rt_type** types) {"); !strings.Contains(body, "g_alloc_error") {
		t.Errorf("rt_init does not build the allocation error:\n%s", body)
	}
}

// An artifact with no entry is started once, by an embedder's call to main or by its first export(C) call;
// without rt_init there, the variant table stays empty.
func TestEntrylessArtifactInitializesRuntime(t *testing.T) {
	t.Parallel()
	ir := emitIR(t, `
export(C) {
    pub fn poke(n: Int) -> Int { n + 1 }
}
`)
	if body := bodyOf(t, ir, "define i32 @main("); !strings.Contains(body, "@kg_init_once(") {
		t.Errorf("main must start the runtime through the once guard:\n%s", body)
	}
	body := bodyOf(t, ir, "define internal void @kg_init_once(")
	for _, want := range []string{"@kg_init_immortals()", "@rt_init(", "@kg_init_statics()", "@rt_once_end("} {
		if !strings.Contains(body, want) {
			t.Errorf("an entry-less artifact must still call %s:\n%s", want, body)
		}
	}
}

// Every export(C) wrapper of an entry-less artifact checks the once state before its body, and opens and closes the termination frame.
func TestEntrylessExportGuardsInitAndFrames(t *testing.T) {
	t.Parallel()
	ir := emitIR(t, `
export(C) {
    pub fn poke(n: Int) -> Int { n + 1 }
}
`)
	if !strings.Contains(ir, "@kg.once = internal global { i32, ptr }") {
		t.Errorf("the once state is not private to the module:\n%s", ir)
	}
	body := bodyOf(t, ir, "define i64 @poke(")
	order := []string{"load atomic i32, ptr @kg.once acquire", "@kg_init_once(i32 0, ptr null)", "@rt_foreign_enter()", "call ", "@rt_foreign_leave(i32 %kg.base)", "ret i64"}
	at := 0
	for _, want := range order {
		i := strings.Index(body[at:], want)
		if i < 0 {
			t.Fatalf("export wrapper lacks %q after offset %d:\n%s", want, at, body)
		}
		at += i + len(want)
	}
}

// An executable's entry runs the init, so its exports carry the frame but no guard.
func TestEntryExportHasNoInitGuard(t *testing.T) {
	t.Parallel()
	ir := emitIR(t, `
export(C) {
    pub fn poke(n: Int) -> Int { n + 1 }
}
print "x"
`)
	body := bodyOf(t, ir, "define i64 @poke(")
	if strings.Contains(body, "kg.once") || strings.Contains(ir, "kg_init_once") {
		t.Errorf("an executable needs no once guard:\n%s", body)
	}
	if !strings.Contains(ir, "@rt_foreign = external hidden ") {
		t.Errorf("an executable's frame state is not declared inline:\n%s", body)
	}
	if !strings.Contains(body, "store i32 %kg.base, ptr @rt_foreign") || strings.Contains(body, "@rt_foreign_enter") {
		t.Errorf("export wrapper is not an inline termination frame:\n%s", body)
	}
}

func TestEntrySymbolNamesTheHostedEntry(t *testing.T) {
	t.Parallel()
	prog := plannedProgram(t, "print \"hi\"\n")
	ir := llgen.EmitWith(prog, llgen.EmitOptions{EntrySymbol: "__main_argc_argv"})
	if !strings.Contains(ir, "define i32 @__main_argc_argv(") || strings.Contains(ir, "define i32 @main(") {
		t.Errorf("wasi entry is not __main_argc_argv:\n%s", bodyOf(t, ir, "define i32 @__main_argc_argv("))
	}
}
