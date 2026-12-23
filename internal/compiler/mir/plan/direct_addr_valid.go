package plan

import (
	"kigumi/internal/compiler/mir"
	midir "kigumi/internal/compiler/mir/ir"
)

func (a *addrFn) valid(l midir.LocalID, pins, foreign []bool) bool {
	if a.defCount(l) != 1 || a.f.Locals[l].Cross || pins[l] {
		return false
	}
	if i, ok := a.param[l]; ok {
		if !a.st.refParam(a.f, i) {
			return false
		}
	} else if !a.defOK(l, *a.defs[l][0], pins, foreign) {
		return false
	}
	for _, u := range a.uses[l] {
		if !a.useOK(l, u) {
			return false
		}
	}
	return true
}

func (a *addrFn) defOK(l midir.LocalID, d midir.Inst, pins, foreign []bool) bool {
	p, f := a.p, a.f
	if p.target(f.Locals[l].Type) != p.target(f.Locals[d.Args[0]].Type) && !a.projectsOp(d) {
		return false
	}
	src := d.Args[0]
	switch d.Op {
	case midir.OpBorrow:
		return a.addr[src] || a.root(src, pins, foreign)
	case midir.OpAlias, midir.OpMove, midir.OpNewCell, midir.OpCellGet:
		return a.addr[src]
	case midir.OpShare:
		return !d.Copy && a.addr[src]
	case midir.OpField, midir.OpFieldMove, midir.OpIndex, midir.OpBuiltin:
		return a.projectsOp(d) && a.needs[l] && (a.addr[src] || a.root(src, pins, foreign)) && a.projects(d)
	}
	return false
}

func (a *addrFn) projectsOp(d midir.Inst) bool {
	return d.Op == midir.OpField || d.Op == midir.OpFieldMove || d.Op == midir.OpIndex || elementAt(d)
}

func (a *addrFn) projects(d midir.Inst) bool {
	t := a.p.target(a.f.Locals[d.Args[0]].Type)
	if d.Op == midir.OpIndex || d.Op == midir.OpBuiltin {
		return a.p.R.IsFixedArray(t)
	}
	return !a.p.R.IsFixedArray(t)
}

func (a *addrFn) root(x midir.LocalID, pins, foreign []bool) bool {
	l := a.f.Locals[x]
	if _, isParam := a.param[x]; isParam && (a.f.Ent == 0 || a.p.EnvABI(a.f) || !a.p.R.DirectParamSlot(a.f.Ent, l.Ent)) {
		return false
	}
	return !pins[x] && !foreign[x] && !l.Cell && !l.Cross && a.p.R.AddrAgg(l.Type) && !a.containerView(x)
}

// An element a collection holds is shared with it, which a copy would not be.
func (a *addrFn) containerView(x midir.LocalID) bool {
	for range 16 {
		ds := a.defs[x]
		if len(ds) != 1 {
			return false
		}
		d := *ds[0]
		switch {
		case d.Op == midir.OpBuiltin && mir.IterBuiltin(d):
			return d.Str != "iter.len" && !a.p.R.IsFixedArray(a.p.target(a.f.Locals[d.Args[0]].Type))
		case renames(d):
			x = d.Args[0]
		default:
			return false
		}
	}
	return false
}
