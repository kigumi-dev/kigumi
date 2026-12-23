package verify_test

import (
	"strings"
	"testing"

	"kigumi/internal/compiler/mir"
	midir "kigumi/internal/compiler/mir/ir"
	mirverify "kigumi/internal/compiler/mir/verify"
	"kigumi/internal/devkit/mirfixture"
)

const summaryCopySrc = `
type Nm = {
    pub name String
    pub n Int
}

fn quiet(n: Nm) -> Int {
    n.n
}

fn main() -> Void! {}
`

func withCopy(t *testing.T, p *mir.Program, name string) {
	t.Helper()
	f := mirfixture.FuncNamed(t, p, name)
	f.Locals = append(f.Locals, midir.Local{Name: "dup", Type: f.Locals[f.Params[0]].Type})
	cp := midir.Inst{Op: midir.OpShare, Copy: true, Dst: midir.LocalID(len(f.Locals) - 1), Args: []midir.LocalID{f.Params[0]}, Node: f.Blocks[0].Insts[0].Node}
	f.Blocks[0].Insts = append([]midir.Inst{cp}, f.Blocks[0].Insts...)
	if len(f.Direct) > 0 {
		f.Direct = append(f.Direct, false)
	}
	if len(f.Slot) > 0 {
		f.Slot = append(f.Slot, -1)
	}
}

func TestVerifyRejectsAnUnchargedCopyInAnAllocationFreeBody(t *testing.T) {
	t.Parallel()
	p := mirfixture.Planned(t, summaryCopySrc)
	withCopy(t, p, "main.quiet")
	err := mirverify.Program(p)
	ve, ok := err.(*mirverify.Error)
	if !ok || ve.Rule != "alloc-claim" || !strings.Contains(ve.Msg, "copies Nm") {
		t.Fatalf("got %v, want an alloc-claim fault for a copy sem never charged", err)
	}
}

func TestVerifyAcceptsAnAllocationFreeBodyWithoutCopies(t *testing.T) {
	t.Parallel()
	p := mirfixture.Planned(t, summaryCopySrc)
	if err := mirverify.Program(p); err != nil {
		t.Fatal(err)
	}
}

const genericCopySrc = `
type Nm = {
    pub name String
    pub n Int
}

fn quiet[T](x: T) -> Int {
    1
}

fn main() -> Void! {
    let k = quiet(Nm { name: "a", n: 1 })
}
`

func TestVerifyAcceptsACopyOfATypeParameterInAGenericBody(t *testing.T) {
	t.Parallel()
	p := mirfixture.Planned(t, genericCopySrc)
	withCopy(t, p, "main.quiet")
	if err := mirverify.Program(p); err != nil {
		t.Fatalf("a copy of T is the instantiation's to charge: %v", err)
	}
}
