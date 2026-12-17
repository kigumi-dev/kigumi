package mobility

import (
	"testing"

	midir "kigumi/internal/compiler/mir/ir"
	"kigumi/internal/compiler/sem"
)

func traceFuture(dst midir.LocalID, body sem.EntityID) []midir.Inst {
	return []midir.Inst{{Op: midir.OpFnItem, Dst: 0, Ent: body}, {Op: midir.OpFutureNew, Dst: dst, Args: []midir.LocalID{0}}}
}
func traceCopy(dst, src midir.LocalID) midir.Inst {
	return midir.Inst{Op: midir.OpAlias, Dst: dst, Args: []midir.LocalID{src}}
}
func traceJump(targets ...midir.BlockID) midir.Term { return midir.Term{Targets: targets} }

func TestFutureTraceSnapshotsAliases(t *testing.T) {
	f := &midir.Func{Locals: make([]midir.Local, 4), Blocks: []midir.Block{{}}}
	inputs := futureBlockInputs(f, nil)
	state := inputs[0]
	for _, in := range traceFuture(1, 10) {
		state.note(in, nil)
	}
	state.note(traceCopy(2, 1), nil)
	for _, in := range traceFuture(1, 20) {
		state.note(in, nil)
	}
	if len(state[2]) != 1 || !state[2][futureSource{kind: futureBody, ent: 10}] {
		t.Fatalf("copy followed later assignment: %v", state[2])
	}
	state.note(midir.Inst{Op: midir.OpCall, Dst: 2}, nil)
	if !state.fact(2)[futureSource{kind: futureUnknown}] || len(state.fact(2)) != 1 {
		t.Fatalf("stale definition: %v", state[2])
	}
}

func TestFutureTraceMergesBranchesAndLoops(t *testing.T) {
	f := &midir.Func{Locals: make([]midir.Local, 4), Blocks: []midir.Block{
		{Term: traceJump(1, 2)},
		{Insts: traceFuture(1, 10), Term: traceJump(3)},
		{Insts: traceFuture(1, 20), Term: traceJump(3)},
		{Insts: []midir.Inst{traceCopy(2, 1)}, Term: traceJump(4)},
		{Insts: traceFuture(1, 30), Term: traceJump(3)},
		{Insts: traceFuture(1, 40), Term: traceJump(3)},
	}}
	inputs := futureBlockInputs(f, nil)
	fact := inputs[3][1]
	for _, ent := range []sem.EntityID{10, 20, 30} {
		if !fact[futureSource{kind: futureBody, ent: ent}] {
			t.Fatalf("missing %d: %v", ent, fact)
		}
	}
	if len(fact) != 3 || inputs[5] != nil {
		t.Fatalf("unreachable definition included: %v", fact)
	}
}

func TestFutureTraceKeepsUnknownAndUnpinnedPaths(t *testing.T) {
	f := &midir.Func{Locals: make([]midir.Local, 3), Blocks: []midir.Block{
		{Term: traceJump(1, 2)},
		{Insts: []midir.Inst{{Op: midir.OpCall, Dst: 1, Ent: 5}, traceCopy(2, 1)}, Term: traceJump(3)},
		{Term: traceJump(3)},
		{},
	}}
	inputs := futureBlockInputs(f, func(ent sem.EntityID) bool { return ent == 5 })
	fact := inputs[3][2]
	if len(fact) != 2 || !fact[futureSource{kind: futureUnpinned}] || !fact[futureSource{kind: futureUnknown}] {
		t.Fatalf("lost possible origin: %v", fact)
	}
}
