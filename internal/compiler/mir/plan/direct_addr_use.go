package plan

import (
	"kigumi/internal/compiler/mir"
	midir "kigumi/internal/compiler/mir/ir"
	"kigumi/internal/compiler/sem"
)

func (a *addrFn) useOK(l midir.LocalID, u useAt) bool {
	if u.term {
		return false
	}
	in, p := *u.in, a.p
	if viewRead(in) && a.pins[in.Dst] && !a.addr[in.Dst] {
		return false
	}
	isRef := p.R.Types.Kind(a.f.Locals[l].Type) == sem.KRef
	switch in.Op {
	case midir.OpField, midir.OpFieldMove:
		return u.k == 0 && !p.R.IsFixedArray(p.target(a.f.Locals[l].Type))
	case midir.OpIndex:
		return u.k == 0 && p.R.IsFixedArray(p.target(a.f.Locals[l].Type))
	case midir.OpSetField:
		return u.k == 0 || !isRef
	case midir.OpSetIndex:
		return u.k == 0 || u.k == 2 && !isRef
	case midir.OpBuiltin:
		return mir.ProtoBuiltin(in) || mir.IterBuiltin(in) && u.k == 0 && p.R.IsFixedArray(p.target(a.f.Locals[l].Type))
	case midir.OpDrop, midir.OpRelease:
		return true
	case midir.OpAlias, midir.OpMove, midir.OpBorrow, midir.OpNewCell:
		return a.addr[in.Dst]
	case midir.OpCellGet:
		return a.addr[in.Dst] || a.copiesOut(l, in)
	case midir.OpShare, midir.OpCopy:
		return !in.Copy && a.addr[in.Dst] || in.Copy && a.copiesOut(l, in)
	case midir.OpCellSet:
		return u.k == 0
	case midir.OpCellTake:
		return a.copiesOut(l, in)
	case midir.OpCall:
		g := p.ByEnt[in.Ent]
		return g != nil && a.st.refParam(g, u.k)
	}
	return false
}

func (a *addrFn) copiesOut(l midir.LocalID, in midir.Inst) bool {
	if !in.Op.Yields() || a.addr[in.Dst] {
		return false
	}
	dst := a.f.Locals[in.Dst]
	return a.p.R.Types.Kind(dst.Type) != sem.KRef && dst.Type == a.p.target(a.f.Locals[l].Type)
}
