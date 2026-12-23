package mir

import (
	"slices"

	midir "kigumi/internal/compiler/mir/ir"
)

// ElidedCopies maps a copy to its source when its one reader is a call argument that accepts it and nothing writes the source in between.
func (p *Program) ElidedCopies(f *midir.Func, accepts func(g *midir.Func, k int) bool) map[midir.LocalID]midir.LocalID {
	uses, defs := map[midir.LocalID]int{}, map[midir.LocalID]int{}
	for _, blk := range f.Blocks {
		for _, in := range blk.Insts {
			for _, a := range in.Args {
				uses[a]++
			}
			if in.Op.Yields() {
				defs[in.Dst]++
			}
		}
		for _, a := range blk.Term.Args {
			uses[a]++
		}
	}
	for _, prm := range f.Params {
		defs[prm]++
	}
	class := p.aliasClasses(f)
	out := map[midir.LocalID]midir.LocalID{}
	for changed := true; changed; {
		changed = false
		for _, blk := range f.Blocks {
			for i, in := range blk.Insts {
				if _, done := out[in.Dst]; done || !p.copyOfDirect(f, in) || uses[in.Dst] != 1 || defs[in.Dst] != 1 {
					continue
				}
				if p.readOnlyByCall(f, blk.Insts[i+1:], in, out, class, accepts) {
					out[in.Dst], changed = in.Args[0], true
				}
			}
		}
	}
	return out
}

func (p *Program) copyOfDirect(f *midir.Func, in midir.Inst) bool {
	switch in.Op {
	case midir.OpAlias, midir.OpMove, midir.OpCopy, midir.OpShare:
	default:
		return false
	}
	return f.IsDirect(in.Dst) && f.IsDirect(in.Args[0]) && f.Locals[in.Dst].Type == f.Locals[in.Args[0]].Type
}

// aliasSet groups the locals that name one storage in a model where an alias shares it; a group is tainted when any member is
// boxed, borrowed, captured or only a view of a box, because a write can then reach it from outside the plain value ops.
type aliasSet struct {
	parent  map[midir.LocalID]midir.LocalID
	tainted map[midir.LocalID]bool
}

func (s *aliasSet) find(l midir.LocalID) midir.LocalID {
	r := l
	for {
		up, ok := s.parent[r]
		if !ok || up == r {
			break
		}
		r = up
	}
	for l != r {
		next := s.parent[l]
		s.parent[l] = r
		l = next
	}
	return r
}

func (s *aliasSet) join(a, b midir.LocalID) {
	ra, rb := s.find(a), s.find(b)
	if ra == rb {
		return
	}
	s.parent[rb] = ra
	if s.tainted[rb] {
		s.tainted[ra] = true
	}
}

func (s *aliasSet) taint(l midir.LocalID) { s.tainted[s.find(l)] = true }

func (s *aliasSet) isTainted(l midir.LocalID) bool { return s.tainted[s.find(l)] }

func (p *Program) aliasClasses(f *midir.Func) *aliasSet {
	s := &aliasSet{parent: map[midir.LocalID]midir.LocalID{}, tainted: map[midir.LocalID]bool{}}
	for i, l := range f.Locals {
		if l.Cell || l.Cross || l.Borrowed || !f.IsDirect(midir.LocalID(i)) {
			s.taint(midir.LocalID(i))
		}
	}
	for _, blk := range f.Blocks {
		for _, in := range blk.Insts {
			if in.Op.Yields() && f.IsAddr(in.Dst) && len(in.Args) > 0 {
				s.join(in.Dst, in.Args[0])
				s.taint(in.Dst)
			}
			switch in.Op {
			case midir.OpAlias, midir.OpMove:
				s.join(in.Dst, in.Args[0])
			case midir.OpBorrow, midir.OpNewCell, midir.OpBoxDirect, midir.OpUnboxDirect:
				s.join(in.Dst, in.Args[0])
				s.taint(in.Dst)
			case midir.OpClosure:
				for _, a := range in.Args {
					s.taint(a)
				}
			}
		}
	}
	return s
}

func (p *Program) readOnlyByCall(f *midir.Func, rest []midir.Inst, c midir.Inst, elided map[midir.LocalID]midir.LocalID, class *aliasSet, accepts func(*midir.Func, int) bool) bool {
	src := c.Args[0]
	if class.isTainted(src) {
		return false
	}
	via := []midir.LocalID{c.Dst}
	for _, in := range rest {
		for _, l := range via {
			k := slices.Index(in.Args, l)
			if k < 0 {
				continue
			}
			if in.Op == midir.OpCall {
				g, ok := p.ByEnt[in.Ent]
				return ok && accepts(g, k)
			}
			if _, ok := elided[in.Dst]; !ok || !p.copyOfDirect(f, in) {
				return false
			}
			via = append(via, in.Dst)
		}
		if p.writesClass(in, src, class) {
			return false
		}
	}
	return false
}

func (p *Program) writesClass(in midir.Inst, src midir.LocalID, class *aliasSet) bool {
	root := class.find(src)
	is := func(l midir.LocalID) bool { return class.find(l) == root }
	if in.Op.Yields() && is(in.Dst) {
		return true
	}
	if len(in.Args) == 0 {
		return false
	}
	switch in.Op {
	case midir.OpSetIndex, midir.OpSetField, midir.OpCellSet, midir.OpCellTake, midir.OpFieldMove:
		return is(in.Args[0])
	case midir.OpMove, midir.OpDrop, midir.OpRelease, midir.OpBorrow:
		return is(in.Args[0])
	case midir.OpBuiltin:
		return is(in.Args[0]) && (in.Str == "iter.at_move" || in.Str == "iter.at_ref")
	case midir.OpCall, midir.OpCallValue, midir.OpCallC, midir.OpFutureNew, midir.OpAsm, midir.OpShell:
		for _, a := range in.Args {
			if is(a) {
				return true
			}
		}
	}
	return false
}
