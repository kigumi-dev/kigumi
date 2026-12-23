package llgen

import (
	"kigumi/internal/compiler/mir"
	mirreach "kigumi/internal/compiler/mir/reach"
	"kigumi/internal/lang/target"
)

// Emit renders the whole program as one LLVM module.
func Emit(p *mir.Program) string { return EmitWith(p, EmitOptions{}) }

// Output is a compiled program: an LLVM module and, when needed, a C shim
// (emit_cshim.go).
type Output struct {
	IR    string
	CShim string
	// Capabilities are reachable Capability macros (mir.CapabilityMacros) the
	// driver passes to rt_core.c as -D flags; nil when Reachable was nil.
	Capabilities []string
	// Unwind asks for the runtime built with KIGUMI_UNWIND: the generated code registers unwind records and sweeps after a faulting drop.
	Unwind bool
	// ExportFrames asks for the runtime built with KIGUMI_EXPORT_FRAME: an export(C) wrapper raises the foreign frame the panic path checks.
	ExportFrames bool
	// Int128 asks for the runtime built with KIGUMI_INT128: some reachable function holds a 128-bit integer.
	Int128 bool
	// FixedArray asks for the runtime built with KIGUMI_FIXED_ARRAY: the program can make a FixedArray val, so the runtime must handle one.
	FixedArray bool
	// StdOps are the -D macros that compile only the rt_std_id cases and the keyed dispatch the IR calls.
	StdOps []string
	// Foreign are the C symbols the IR declares, sorted.
	Foreign []string
}

// EmitOptions selects the entry point: a hosted `main`, or `kigumi_main`
// for a freestanding target.
type EmitOptions struct {
	Freestanding bool
	// Library emits an embedder-controlled hosted library: no process main,
	// a kigumi_main init helper, and hidden internal symbols.
	Library bool
	// EntrySymbol names the hosted entry function; "" is `main`.
	EntrySymbol string
	// SymbolPrefix is what the target prepends to C symbol names ("_" on
	// Mach-O); module-level asm has to spell it out explicitly.
	SymbolPrefix string
	// Reachable, when set, skips a Func this reachability result does not
	// keep; nil emits every lowered function, as every direct llgen test does.
	Reachable *mirreach.Reachability
	// AbiCheck makes the entry verify, before anything else runs, that the linked runtime reports the fingerprint BindAbi installs.
	AbiCheck bool
	// PerOp has the module define rt_std_id over per-op runtime functions instead of calling the runtime's one switch.
	PerOp bool
	// Catch lets the build unwind on a panic; it also needs the runtime built with KIGUMI_TASK_CATCH.
	Catch bool
	// Layout is the target's C layout and calling convention (pointer width,
	// integer extension, aggregate limit). The zero value is
	// target.Default(), 64-bit x86 on Linux, which every direct llgen test
	// relies on.
	Layout target.Layout
}

func EmitWith(p *mir.Program, opts EmitOptions) string { return EmitProgram(p, opts).IR }
