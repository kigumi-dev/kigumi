package plan

import (
	midir "kigumi/internal/compiler/mir/ir"
	"kigumi/internal/compiler/sem"
	"kigumi/internal/compiler/syntax"
)

// charged leaves out a body without an entity and a generic body that runs only as its instances.
func (p *planner) charged(f *midir.Func) bool { return f.Ent != 0 && !p.InstanceOnly[f.Ent] }

// chargeGenerics also charges an instance-only generic, as the type it copies, so callers decide each instantiation themselves.
func (p *planner) chargeGenerics(sites []sem.CopySite) []sem.CopySite {
	out := append([]sem.CopySite(nil), sites...)
	for _, s := range sites {
		gen := p.genericOf(s.Owner)
		if gen == s.Owner || !p.InstanceOnly[gen] {
			continue
		}
		s.Owner = gen
		if gf := p.ByEnt[gen]; gf != nil {
			if t, elem, ok := p.genericCopyType(gf, s.Node); ok {
				if elem {
					s.Held, s.Boxed, s.Elem, s.Type = false, false, true, t
					out = append(out, s)
					continue
				}
				s.Type = t
			}
		}
		out = append(out, s)
	}
	return out
}

// genericCopyType is the type of the value gf copies at node when that type mentions type parameters.
func (p *planner) genericCopyType(gf *midir.Func, node syntax.NodeID) (t sem.TypeID, elem, ok bool) {
	for _, blk := range gf.Blocks {
		for _, in := range blk.Insts {
			if p.SiteNode(gf, in) != node {
				continue
			}
			switch {
			case in.Op == midir.OpShare && in.Copy:
				t, elem = gf.Locals[in.Args[0]].Type, false
			case in.Op == midir.OpCall:
				t, _ = p.GenericElemCopy(gf, in)
				elem = true
			default:
				continue
			}
			if t != 0 && len(p.R.Types.Params(t)) > 0 {
				return t, elem, true
			}
		}
	}
	return 0, false, false
}

func (p *planner) genericOf(ent sem.EntityID) sem.EntityID {
	if in, ok := p.R.InstanceOf(ent); ok {
		return in.Gen
	}
	return p.R.ClosureOrigin(ent)
}
