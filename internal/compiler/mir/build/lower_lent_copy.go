package build

import (
	"maps"
	"slices"

	"kigumi/internal/compiler/hir"
	midir "kigumi/internal/compiler/mir/ir"
	"kigumi/internal/compiler/sem"
	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/diag"
)

// noteLent records an argument f lends in place for a call that wrote no `&`.
func (p *lowering) noteLent(f *midir.Func, n syntax.NodeID) {
	if p.lent == nil {
		p.lent = map[*midir.Func]map[syntax.NodeID]bool{}
	}
	if p.lent[f] == nil {
		p.lent[f] = map[syntax.NodeID]bool{}
	}
	p.lent[f][n] = true
}

// checkLent runs f's borrow checks and reports whether they rejected f while f lends such an argument in place.
func (p *lowering) checkLent(f *midir.Func) bool {
	before := errorCount(f.Diags)
	p.borrow.Check(f)
	return len(p.lent[f]) > 0 && errorCount(f.Diags) > before
}

// relowerCopying replaces each rejected body with one lending its arguments through the temporary copy: lending in
// place only saved the copy. Each top-level body is lowered to HIR once for all its rejected bodies, closures included.
func (p *lowering) relowerCopying(rejected []pendingCheck) {
	var tops []sem.EntityID
	byTop := map[sem.EntityID][]pendingCheck{}
	for _, c := range rejected {
		top, ok := p.top[c.f]
		if !ok {
			continue
		}
		if byTop[top] == nil {
			tops = append(tops, top)
		}
		byTop[top] = append(byTop[top], c)
	}
	saved := p.cur
	p.relowering = true
	for _, top := range tops {
		copied := map[syntax.NodeID]bool{}
		for _, c := range byTop[top] {
			maps.Copy(copied, p.lent[c.f])
		}
		topHIR, closures := hir.LowerCopying(p.R, top, copied)
		for _, c := range byTop[top] {
			hf := topHIR
			if c.f.Ent != top {
				hf = closures[c.f.Ent]
			}
			if g := p.replaceBody(c.f, top, hf); g != nil {
				p.cur = c.cur
				p.borrow.Check(g)
			}
		}
	}
	p.relowering, p.cur = false, saved
}

func (p *lowering) replaceBody(f *midir.Func, top sem.EntityID, hf *hir.Func) *midir.Func {
	at := slices.Index(p.Funcs, f)
	if hf == nil || at < 0 {
		return nil
	}
	b := p.lowerBody(hf)
	g := b.fn
	p.Funcs[at] = g
	p.ByEnt[f.Ent], p.top[g] = g, top
	delete(p.top, f)
	delete(p.Moves, f)
	delete(p.lent, f)
	b.finishBody()
	return g
}

func errorCount(ds []diag.Diagnostic) int {
	n := 0
	for _, d := range ds {
		if d.Severity == diag.Error {
			n++
		}
	}
	return n
}
