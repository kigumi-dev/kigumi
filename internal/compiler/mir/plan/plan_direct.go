package plan

import (
	"kigumi/internal/compiler/mir"
	midir "kigumi/internal/compiler/mir/ir"
	mirlayout "kigumi/internal/compiler/mir/layout"
	"kigumi/internal/compiler/sem"
)

// PlanDirect, not the backend, decides every crossing between the unboxed and boxed forms.
func PlanDirect(p *mir.Program) error { return (&planner{Program: p}).planDirect() }

func (p *planner) planDirect() error {
	p.Entries = nil
	p.lendByValue()
	fs := p.AllFuncs()
	p.addrs = p.planAddrs(fs)
	pins := make([][]bool, len(fs))
	for i, f := range fs {
		p.markDirectPrims(f)
		pins[i] = p.unpinEnv(f, p.pinnedGiven(f, p.addrs.of(f)))
		f.DSig = p.directSig(f, pins[i])
	}
	for i, f := range fs {
		f.Addr = p.addrs.padded(f)
		f.Direct = p.classifyDirect(f, pins[i])
		p.settlePrims(f, pins[i])
	}
	for _, f := range fs {
		settleElided(f)
		p.crossFunc(f)
		p.settleValueArgs(f)
		p.markFixed(f)
		if f.Async {
			p.slotHeldBoxes(f)
			mirlayout.LayoutFrame(p.R, f)
		}
	}
	p.buildEntries(fs)
	p.chargeCopies()
	return nil
}

func (p *planner) crossFunc(f *midir.Func) {
	countless := p.countlessRefs(f)
	for bid := range f.Blocks {
		blk := &f.Blocks[bid]
		out := make([]midir.Inst, 0, len(blk.Insts))
		for _, in := range blk.Insts {
			out = p.crossInst(f, in, out, countless)
		}
		blk.Insts = out
		p.crossReturn(f, blk, countless)
	}
}

func (p *planner) crossInst(f *midir.Func, in midir.Inst, out []midir.Inst, countless []bool) []midir.Inst {
	src := in
	var after []midir.Inst
	converted := make([]bool, len(src.Args))
	for i, a := range src.Args {
		if pre, tmp, post, ok := p.refConversion(f, src, i, a); ok {
			out, after = append(out, pre...), append(after, post...)
			in.Args = replaceArg(in.Args, i, tmp)
			converted[i] = true
		}
	}
	for i, a := range src.Args {
		if converted[i] {
			continue
		}
		cross, ct, ok := p.argCross(f, src, i, a)
		if !ok {
			continue
		}
		t := crossTemp(f, ct, cross == midir.OpUnboxDirect)
		out = append(out, midir.Inst{Op: cross, Dst: t, Type: ct, Args: []midir.LocalID{a}, Node: in.Node, Lent: countless[a]})
		in.Args = replaceArg(in.Args, i, t)
	}
	cross, ct, ok := p.dstCross(f, in)
	if !ok {
		return append(append(out, in), after...)
	}
	dst := in.Dst
	in.Dst = crossTemp(f, ct, cross == midir.OpBoxDirect)
	out = append(out, in, midir.Inst{Op: cross, Dst: dst, Type: ct, Args: []midir.LocalID{in.Dst}, Node: in.Node})
	return append(out, after...)
}

func (p *planner) argCross(f *midir.Func, in midir.Inst, i int, a midir.LocalID) (midir.Opcode, sem.TypeID, bool) {
	want := p.ArgPos(f, in, i)
	switch {
	case f.IsDirect(a) && want == 0:
		return midir.OpBoxDirect, p.WholePos(f, a), true
	case !f.IsDirect(a) && want != 0:
		return midir.OpUnboxDirect, want, true
	}
	return midir.OpNop, 0, false
}

func (p *planner) dstCross(f *midir.Func, in midir.Inst) (midir.Opcode, sem.TypeID, bool) {
	if !in.Op.Yields() {
		return midir.OpNop, 0, false
	}
	want := p.DstPos(f, in)
	switch {
	case f.IsDirect(in.Dst) && want == 0:
		return midir.OpUnboxDirect, p.WholePos(f, in.Dst), true
	case !f.IsDirect(in.Dst) && want != 0:
		return midir.OpBoxDirect, want, true
	}
	return midir.OpNop, 0, false
}

func (p *planner) crossReturn(f *midir.Func, blk *midir.Block, countless []bool) {
	if blk.Term.Op != midir.TermReturn {
		return
	}
	a := blk.Term.Args[0]
	cross, ct, ok := p.returnCross(f, a)
	if !ok {
		return
	}
	t := crossTemp(f, ct, cross == midir.OpUnboxDirect)
	blk.Insts = append(blk.Insts, midir.Inst{Op: cross, Dst: t, Type: ct, Args: []midir.LocalID{a}, Lent: countless[a]})
	blk.Term.Args = replaceArg(blk.Term.Args, 0, t)
}

// The result is one more position the signature fixes, so it crosses the same way an argument does.
func (p *planner) returnCross(f *midir.Func, a midir.LocalID) (midir.Opcode, sem.TypeID, bool) {
	carried := f.DSig.Result()
	switch {
	case f.IsDirect(a) && carried == 0:
		return midir.OpBoxDirect, p.WholePos(f, a), true
	case !f.IsDirect(a) && carried != 0:
		return midir.OpUnboxDirect, carried, true
	}
	return midir.OpNop, 0, false
}
