package plan

import (
	"fmt"

	midir "kigumi/internal/compiler/mir/ir"
	"kigumi/internal/compiler/sem"
)

// The callee works on a copy of a boxed argument, which a mutable reference writes back after the call.
func (p *planner) refConversion(f *midir.Func, in midir.Inst, i int, a midir.LocalID) (pre []midir.Inst, tmp midir.LocalID, post []midir.Inst, ok bool) {
	if in.Op != midir.OpCall || f.IsDirect(a) {
		return nil, 0, nil, false
	}
	g := p.ByEnt[in.Ent]
	if g == nil || g.DSig.Ref(i) == midir.ByValue {
		return nil, 0, nil, false
	}
	t := g.DSig.Param(i)
	tmp = directTemp(f, t)
	pre = []midir.Inst{{Op: midir.OpLoadBox, Dst: tmp, Type: t, Args: []midir.LocalID{a}, Node: in.Node}}
	if g.DSig.Ref(i) == midir.ByMutRef {
		post = append(post, midir.Inst{Op: midir.OpStoreBack, Type: t, Args: []midir.LocalID{a, tmp}, Node: in.Node})
	}
	post = append(post, midir.Inst{Op: midir.OpRelease, Args: []midir.LocalID{tmp}, Node: in.Node})
	return pre, tmp, post, true
}

func directTemp(f *midir.Func, t sem.TypeID) midir.LocalID {
	f.Locals = append(f.Locals, midir.Local{Name: fmt.Sprintf("r%d", len(f.Locals)), Type: t})
	f.Direct = append(f.Direct, true)
	if len(f.Addr) > 0 {
		f.Addr = append(f.Addr, false)
	}
	if len(f.Slot) > 0 {
		f.Slot = append(f.Slot, -1)
	}
	return midir.LocalID(len(f.Locals) - 1)
}
