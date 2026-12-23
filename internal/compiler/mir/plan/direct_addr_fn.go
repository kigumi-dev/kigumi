package plan

import (
	midir "kigumi/internal/compiler/mir/ir"
)

var nopInst = midir.Inst{Op: midir.OpNop}

type useAt struct {
	in   *midir.Inst
	k    int
	term bool
}

type addrFn struct {
	p     *planner
	f     *midir.Func
	st    *addrState
	defs  map[midir.LocalID][]*midir.Inst
	uses  map[midir.LocalID][]useAt
	param map[midir.LocalID]int
	needs []bool
	addr  []bool
	pins  []bool
}

func (p *planner) analyzeAddrs(f *midir.Func, st *addrState) []bool {
	a := &addrFn{p: p, f: f, st: st, addr: make([]bool, len(f.Locals))}
	if f.Async {
		return a.addr
	}
	a.index()
	a.seed()
	a.prune()
	return a.addr
}

func (a *addrFn) index() {
	f := a.f
	a.defs = map[midir.LocalID][]*midir.Inst{}
	a.uses = map[midir.LocalID][]useAt{}
	a.param = map[midir.LocalID]int{}
	a.needs = make([]bool, len(f.Locals))
	for i, prm := range f.Params {
		a.param[prm] = i
	}
	for bi := range f.Blocks {
		blk := &f.Blocks[bi]
		for ii := range blk.Insts {
			in := &blk.Insts[ii]
			if in.Op.Yields() {
				a.defs[in.Dst] = append(a.defs[in.Dst], in)
			}
			for k, l := range in.Args {
				a.uses[l] = append(a.uses[l], useAt{in: in, k: k})
			}
			switch in.Op {
			case midir.OpSetField, midir.OpSetIndex, midir.OpBorrow, midir.OpNewCell:
				a.needs[in.Args[0]] = true
			}
		}
		for k, l := range blk.Term.Args {
			a.uses[l] = append(a.uses[l], useAt{in: &nopInst, k: k, term: true})
		}
	}
	for changed := true; changed; {
		changed = false
		for _, blk := range f.Blocks {
			for _, in := range blk.Insts {
				if (renames(in) || viewRead(in)) && a.needs[in.Dst] && !a.needs[in.Args[0]] {
					a.needs[in.Args[0]], changed = true, true
				}
			}
		}
	}
}

func viewRead(in midir.Inst) bool {
	return in.Op == midir.OpField || in.Op == midir.OpFieldMove || in.Op == midir.OpIndex || in.Op == midir.OpCellGet || elementAt(in)
}

func elementAt(in midir.Inst) bool {
	return in.Op == midir.OpBuiltin && (in.Str == "iter.at" || in.Str == "iter.at_ref")
}

func renames(in midir.Inst) bool {
	return in.Op == midir.OpAlias || in.Op == midir.OpMove || in.Op == midir.OpShare && !in.Copy
}

func (a *addrFn) defCount(l midir.LocalID) int {
	n := len(a.defs[l])
	if _, ok := a.param[l]; ok {
		n++
	}
	return n
}

func (a *addrFn) seed() {
	p, f := a.p, a.f
	for i, prm := range f.Params {
		if a.st.refParam(f, i) {
			a.addr[prm] = true
		}
	}
	for l, ds := range a.defs {
		if len(ds) != 1 || !p.addressable(f.Locals[l].Type) {
			continue
		}
		switch ds[0].Op {
		case midir.OpBorrow, midir.OpAlias, midir.OpMove, midir.OpShare, midir.OpNewCell, midir.OpCellGet:
			a.addr[l] = true
		case midir.OpField, midir.OpFieldMove, midir.OpIndex, midir.OpBuiltin:
			a.addr[l] = a.needs[l] && (ds[0].Op != midir.OpBuiltin || elementAt(*ds[0]))
		}
	}
}

func (a *addrFn) prune() {
	for changed := true; changed; {
		changed = false
		pins, foreign := a.p.pinnedGiven(a.f, a.addr), foreignLocalsOf(a.f, a.addr, a.p.R.Types)
		a.pins = pins
		for l := range a.addr {
			if a.addr[l] && !a.valid(midir.LocalID(l), pins, foreign) {
				a.addr[l], changed = false, true
			}
		}
	}
}
