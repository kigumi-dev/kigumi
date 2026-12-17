package plan_test

import (
	"testing"

	midir "kigumi/internal/compiler/mir/ir"
	"kigumi/internal/compiler/sem"
	"kigumi/internal/devkit/mirfixture"
)

// droplentSnapshotSrc snapshots the borrowed parameter across the `?` branch
// that evaluates the second argument (ARG2-3).
const droplentSnapshotSrc = `
type Fault = { pub msg String }
fn Fault.message(self) -> String { self.msg }

type Reader = { pub s String }
fn Reader.read(self) -> String! { Ok(self.s) }

fn takeTwo(a: &Reader, b: &String) -> String { "${a.s}:${b}" }

fn h(r: &Reader) -> String! {
    Ok(takeTwo(r, &(r.read()?)))
}

fn main() -> Void! {
    let r = Reader { s: "world" }
    print "${h(&r)?}"
}
`

// TestPlanKeepsASnapshotOfABorrowedArgumentUnowned: the copy taken before a
// `?` snapshot is a reference this frame does not own, so plan-rc must not
// release it (a release the verifier reports as a droplent ICE).
func TestPlanKeepsASnapshotOfABorrowedArgumentUnowned(t *testing.T) {
	t.Parallel()
	p := mirfixture.Planned(t, droplentSnapshotSrc)
	h := mirfixture.FuncNamed(t, p, "main.h")
	if n := aliasReleases(h); n != 0 {
		t.Errorf("main.h releases %d aliases, but its snapshot only borrows:\n%s", n, p.Dump())
	}
	// The same frame still releases the temporary a `?` payload reads, so the
	// borrowed snapshot did not disable ordinary release planning.
	released := releasedLocals(h)
	payload, ok := mirfixture.FirstOp(h, midir.OpPayload)
	if !ok {
		t.Fatalf("main.h has no payload read:\n%s", p.Dump())
	}
	if released[payload.Dst] == 0 {
		t.Errorf("main.h never releases the payload temporary %%t%d:\n%s", payload.Dst, p.Dump())
	}
}

// TestPlanReleasesNoMoveOfABorrowedTemp: a move out of a lent reference, or
// out of a temporary only borrowing one, holds no count either.
func TestPlanReleasesNoMoveOfABorrowedTemp(t *testing.T) {
	t.Parallel()
	p := mirfixture.Program(t)
	ent := p.R.Types.ErrorEnt()
	ref := p.R.Types.Ref(sem.TyI64, false)
	locals := []midir.Local{{Name: "r", Type: ref, Ent: ent}, {Name: "t1", Type: ref}, {Name: "t2", Type: ref}, {Name: "t3", Type: sem.TyBool}}
	jump := func(b midir.BlockID) midir.Term { return midir.Term{Op: midir.TermJump, Targets: []midir.BlockID{b}} }
	f := mirfixture.Fn("moveborrow", sem.TyBool, locals,
		midir.Block{Insts: []midir.Inst{{Op: midir.OpMove, Dst: 1, Args: []midir.LocalID{0}}}, Term: jump(1)},
		midir.Block{Insts: []midir.Inst{{Op: midir.OpMove, Dst: 2, Args: []midir.LocalID{1}}}, Term: jump(2)},
		midir.Block{Insts: []midir.Inst{{Op: midir.OpIsType, Dst: 3, Args: []midir.LocalID{2}}}, Term: mirfixture.Ret(3)})
	f.Params = []midir.LocalID{0}
	planRC(t, f, p)
	if got := releasedLocals(f); len(got) != 0 {
		t.Fatalf("a move of a borrowed reference earns a release: %v\n%s", got, p.Dump())
	}
}

// TestPlanReleasesNoLentUnbox: unboxing out of a borrowed reference is lent,
// so the verifier treats its result as unowned and plan-rc must agree.
func TestPlanReleasesNoLentUnbox(t *testing.T) {
	t.Parallel()
	p := mirfixture.Program(t)
	ent := p.R.Types.ErrorEnt()
	ref := p.R.Types.Ref(sem.TyI64, false)
	locals := []midir.Local{{Name: "r", Type: ref, Ent: ent}, {Name: "t1", Type: ref}, {Name: "t2", Type: sem.TyBool}}
	f := mirfixture.Fn("lentunbox", sem.TyBool, locals,
		midir.Block{Insts: []midir.Inst{{Op: midir.OpUnboxDirect, Dst: 1, Args: []midir.LocalID{0}, Lent: true}}, Term: midir.Term{Op: midir.TermJump, Targets: []midir.BlockID{1}}},
		midir.Block{Insts: []midir.Inst{{Op: midir.OpIsType, Dst: 2, Args: []midir.LocalID{1}}}, Term: mirfixture.Ret(2)})
	f.Params = []midir.LocalID{0}
	planRC(t, f, p)
	if got := releasedLocals(f); len(got) != 0 {
		t.Fatalf("a lent unbox earns a release: %v\n%s", got, p.Dump())
	}
}
