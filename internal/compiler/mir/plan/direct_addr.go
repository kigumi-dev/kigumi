package plan

import (
	midir "kigumi/internal/compiler/mir/ir"
	"kigumi/internal/compiler/sem"
)

type addrState struct {
	params map[lendParam]bool
	locals map[*midir.Func][]bool
}

func (s *addrState) of(f *midir.Func) []bool {
	if s == nil {
		return nil
	}
	return s.locals[f]
}

func (s *addrState) padded(f *midir.Func) []bool {
	out := make([]bool, len(f.Locals))
	copy(out, s.of(f))
	return out
}

func (s *addrState) refParam(f *midir.Func, i int) bool { return s != nil && s.params[lendParam{f, i}] }

func (p *planner) target(t sem.TypeID) sem.TypeID {
	if p.R.Types.Kind(t) == sem.KRef {
		return p.R.Types.Node(t).Elem
	}
	return t
}

func (p *planner) addressable(t sem.TypeID) bool { return p.R.AddrAgg(p.target(t)) }

func (p *planner) planAddrs(fs []*midir.Func) *addrState {
	s := &addrState{params: map[lendParam]bool{}, locals: map[*midir.Func][]bool{}}
	for _, f := range fs {
		for i := range f.Params {
			if p.refParamCandidate(f, i) {
				s.params[lendParam{f, i}] = true
			}
		}
	}
	for changed := true; changed; {
		changed = false
		for _, f := range fs {
			a := p.analyzeAddrs(f, s)
			s.locals[f] = a
			for i, prm := range f.Params {
				if s.params[lendParam{f, i}] && !a[prm] {
					delete(s.params, lendParam{f, i})
					changed = true
				}
			}
		}
	}
	return s
}

func (p *planner) refParamCandidate(f *midir.Func, i int) bool {
	if f.Async || f.Ent == 0 || f.HasEnv || f.Wraps != nil || len(f.Blocks) == 0 || p.R.Entity(f.Ent).Kind != sem.EntFn {
		return false
	}
	l := f.Locals[f.Params[i]]
	if l.Ent == 0 || !p.R.DirectRefParamSlot(f.Ent, l.Ent) {
		return false
	}
	if p.R.Types.Kind(l.Type) == sem.KRef {
		return p.addressable(l.Type)
	}
	return l.Cell && p.R.IsMutSelf(l.Ent) && p.addressable(l.Type)
}
