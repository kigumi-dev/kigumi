package mobility

import (
	"testing"

	midir "kigumi/internal/compiler/mir/ir"
	opdef "kigumi/internal/compiler/mir/ops"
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
		{Insts: []midir.Inst{traceCopy(2, 1), {Op: midir.OpAwait, Dst: 3, Args: []midir.LocalID{2}}}, Term: traceJump(4)},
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
		{Insts: []midir.Inst{{Op: midir.OpAwait, Dst: 0, Args: []midir.LocalID{2}}}},
	}}
	inputs := futureBlockInputs(f, func(ent sem.EntityID) bool { return ent == 5 })
	fact := inputs[3][2]
	if len(fact) != 2 || !fact[futureSource{kind: futureUnpinned}] || !fact[futureSource{kind: futureUnknown}] {
		t.Fatalf("lost possible origin: %v", fact)
	}
}

func TestFutureTraceDropsDeadFactsBetweenBlocks(t *testing.T) {
	const blocks = 128
	f := &midir.Func{Locals: make([]midir.Local, 8192), Blocks: make([]midir.Block, blocks)}
	for b := range f.Blocks {
		future := midir.LocalID(b + 1)
		f.Blocks[b].Insts = append(traceFuture(future, 10), midir.Inst{Op: midir.OpAwait, Dst: future + blocks, Args: []midir.LocalID{future}})
		if b+1 < blocks {
			f.Blocks[b].Term = traceJump(midir.BlockID(b + 1))
		}
	}
	for b, input := range futureBlockInputs(f, nil) {
		if input == nil || len(input) != 0 {
			t.Fatalf("block %d retained %d dead local facts", b, len(input))
		}
	}
}

func TestFutureTraceFollowsAliasesAcrossBlocks(t *testing.T) {
	handoff, ok := opdef.StdOpIdOf("TASK_HANDOFF")
	if !ok {
		t.Fatal("missing TASK_HANDOFF")
	}
	for _, tc := range []struct {
		name string
		sink midir.Inst
	}{
		{"await", midir.Inst{Op: midir.OpAwait, Dst: 4, Args: []midir.LocalID{2}}},
		{"handoff", midir.Inst{Op: midir.OpCall, Dst: 4, Args: []midir.LocalID{3, 2}, Prim: opdef.PrimitiveId(handoff) + 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &midir.Func{Locals: make([]midir.Local, 5), Blocks: []midir.Block{
				{Insts: []midir.Inst{{Op: midir.OpFnItem, Dst: 0, Ent: 10}}, Term: traceJump(1)},
				{Insts: []midir.Inst{{Op: midir.OpFutureNew, Dst: 1, Args: []midir.LocalID{0}}}, Term: traceJump(2)},
				{Insts: []midir.Inst{traceCopy(2, 1)}, Term: traceJump(3)},
				{Insts: []midir.Inst{tc.sink}},
			}}
			inputs := futureBlockInputs(f, nil)
			for b, kind := range []uint8{futureItem, futureBody, futureBody} {
				fact := inputs[b+1][midir.LocalID(b)]
				if len(fact) != 1 || !fact[futureSource{kind: kind, ent: 10}] {
					t.Fatalf("block %d lost origin: %v", b+1, fact)
				}
			}
		})
	}
}
