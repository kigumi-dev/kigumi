package mobility

import (
	"kigumi/internal/compiler/mir"
	midir "kigumi/internal/compiler/mir/ir"
	"kigumi/internal/compiler/sem"
)

// An awaited operand parks in the awaiter's own frame until it is ready, so
// whatever pins it pins the awaiter; the fixpoint follows that to a stop.
func Refine(p *mir.Program) {
	for changed := true; changed; {
		changed = false
		for _, f := range p.AllFuncs() {
			if !f.Async || p.R.Entity(f.Ent).Kind != sem.EntFn {
				continue
			}
			info := p.R.Fn(f.Ent)
			if info.Mobility != sem.MobilityMigratable {
				continue
			}
			if by, pinned := awaitedPin(p, f); pinned {
				info.Mobility, info.BoundBy = sem.MobilityExecutorBound, by
				changed = true
			}
		}
	}
}

// awaitedPin names what a resume on another worker would have to carry: the
// callee's own reason where the body is known, the operand's type otherwise.
func awaitedPin(p *mir.Program, f *midir.Func) (string, bool) {
	hasAwait := false
	for _, blk := range f.Blocks {
		for _, in := range blk.Insts {
			hasAwait = hasAwait || in.Op == midir.OpAwait
		}
	}
	if !hasAwait {
		return "", false
	}
	unpinned := func(ent sem.EntityID) bool { return p.R.IsTaskYieldNow(ent) || p.R.IsChannelWait(ent) }
	inputs := futureBlockInputs(f, unpinned)
	for b, blk := range f.Blocks {
		t := inputs[b].clone()
		if t == nil {
			continue
		}
		for _, in := range blk.Insts {
			t.note(in, unpinned)
			if in.Op != midir.OpAwait || len(in.Args) != 1 {
				continue
			}
			for _, source := range t.fact(in.Args[0]).sources() {
				switch source.kind {
				case futureUnpinned:
					continue
				case futureBody:
					if callee := p.R.Fn(source.ent); callee.Mobility == sem.MobilityExecutorBound {
						return callee.BoundBy, true
					}
				default:
					if ty := f.Locals[in.Args[0]].Type; !p.R.IsSendInFrame(ty, f.Ent) {
						return p.R.TypeString(ty), true
					}
				}
			}
		}
	}
	return "", false
}
