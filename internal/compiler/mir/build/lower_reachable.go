package build

import (
	"slices"

	"kigumi/internal/compiler/hir"
	"kigumi/internal/compiler/mir"
	midir "kigumi/internal/compiler/mir/ir"
	ownquery "kigumi/internal/compiler/mir/ownership"
	borrowpass "kigumi/internal/compiler/mir/ownership/borrow"
	mirreach "kigumi/internal/compiler/mir/reach"
	"kigumi/internal/compiler/sem"
	"kigumi/internal/compiler/syntax"
)

// lowering is Build's state: which top-level body is being lowered, and which body each Func came from.
type lowering struct {
	*mir.Program
	rootKeep func(string) bool
	cur      sem.EntityID
	top      map[*midir.Func]sem.EntityID
	tried    map[sem.EntityID]bool
	checks   []pendingCheck
	lent     map[*midir.Func]map[syntax.NodeID]bool
	// relowering marks a body lowered again, whose comptime blocks keep the functions they were lowered to first.
	relowering bool
	borrow     *borrowpass.Analyzer
	input      *ownquery.Input
}

func (p *lowering) lowerable(id sem.EntityID) bool {
	if !p.hasLowerableBody(id) {
		return false
	}
	if p.R.BodySkipped(id) {
		p.Skipped = append(p.Skipped, id)
		return false
	}
	return true
}

func (p *lowering) hasLowerableBody(id sem.EntityID) bool {
	if _, minted := p.R.InstanceOf(id); minted {
		return false
	}
	return hir.Lowerable(p.R, id)
}

// lowerReachable lowers the roots in entity order, then whatever the reachability walk finds from them.
func (p *lowering) lowerReachable(all bool) {
	p.top, p.tried = map[*midir.Func]sem.EntityID{}, map[sem.EntityID]bool{}
	roots := p.lowerRoots(all)
	for _, id := range roots {
		p.lowerTop(id)
	}
	if !all {
		scanned := make([]mirreach.Body, len(p.Comptime))
		for i, cf := range p.Comptime {
			scanned[i] = mirreach.Body{Func: cf.Func, Ent: cf.Owner.Ent}
		}
		mirreach.Lower(p.R, p.ByEnt, roots, scanned, p.lowerTop, p.lowerable)
	}
	p.runPendingChecks()
	top := p.top
	slices.SortStableFunc(p.Funcs, func(a, b *midir.Func) int { return p.compareTop(top[a], top[b]) })
	if !all {
		left := make([]bool, len(p.R.Entities))
		for i := 1; i < len(left); i++ {
			left[i] = p.ByEnt[sem.EntityID(i)] == nil && p.hasLowerableBody(sem.EntityID(i))
		}
		p.SetUnlowered(left)
	}
}

// lowerRoots lists, in entity order, the bodies lowered whether or not anything reaches them.
func (p *lowering) lowerRoots(all bool) []sem.EntityID {
	r := p.R
	comptime := map[sem.EntityID]bool{}
	for _, site := range r.Comptime {
		comptime[p.topOf(site.Fn)] = true
	}
	main := r.MainFn()
	var roots []sem.EntityID
	for i := 1; i < len(r.Entities); i++ {
		id := sem.EntityID(i)
		if p.hasLowerableBody(id) && (all || comptime[id] || p.alwaysLowered(id, main) && p.keepsRoot(id)) && p.lowerable(id) {
			roots = append(roots, id)
		}
	}
	slices.SortStableFunc(roots, p.compareTop)
	return roots
}

func (p *lowering) compareTop(a, b sem.EntityID) int {
	switch {
	case a == b:
		return 0
	case p.R.EntityBefore(a, b):
		return -1
	}
	return 1
}

func (p *lowering) keepsRoot(id sem.EntityID) bool {
	return p.rootKeep == nil || p.rootKeep(p.R.Packages[p.R.Entity(id).Pkg].Path)
}

func (p *lowering) alwaysLowered(id, main sem.EntityID) bool {
	r := p.R
	e := r.Entity(id)
	if pkg := r.Packages[e.Pkg]; !pkg.Std && pkg.Module == "" {
		return true
	}
	switch e.Kind {
	case sem.EntTest, sem.EntImplicitMain:
		return true
	}
	return id == main || r.Fn(id).Export != ""
}

func (p *lowering) topOf(id sem.EntityID) sem.EntityID {
	for id != 0 && p.R.Entity(id).Kind == sem.EntClosure {
		id = p.R.Entity(id).Parent
	}
	return id
}

func (p *lowering) lowerTop(id sem.EntityID) {
	if p.tried[id] || !p.lowerable(id) {
		return
	}
	p.tried[id] = true
	saved := p.cur
	p.cur = id
	p.build(hir.Lower(p.R, id))
	p.cur = saved
}

// calleeBody is ent's MIR only if lowering every body in entity order would have built it before the current one,
// so a borrow check decides the same however much of the program is lowered.
func (p *lowering) calleeBody(ent sem.EntityID) (*midir.Func, bool) {
	if ent >= p.cur || !p.lowerable(ent) {
		return nil, false
	}
	p.lowerTop(ent)
	f, ok := p.ByEnt[ent]
	return f, ok
}

// noteMoves keeps the roots the move analysis found for the REPL's cell probe.
func (p *lowering) noteMoves(f *midir.Func, moves []ownquery.MoveEvent) {
	if len(moves) == 0 {
		return
	}
	if p.Moves == nil {
		p.Moves = map[*midir.Func][]midir.LocalID{}
	}
	out := p.Moves[f]
	for root := range ownquery.MovedRoots(p.input, f, moves) {
		out = append(out, root)
	}
	p.Moves[f] = out
}
