package driver_test

import (
	"testing"

	"kigumi/internal/compiler/mir"
	mirreach "kigumi/internal/compiler/mir/reach"
	"kigumi/internal/compiler/sem"
)

// Fuzz mode emits only what focusOf keeps, so damage in a function nothing changed or names goes unseen there; the sweeps still emit everything.
func (m *mutator) focusOf(p *mir.Program) *mirreach.Reachability {
	fs := allFuncs(p)
	changed := map[sem.EntityID]bool{}
	for _, f := range fs {
		if !m.shared[f] {
			changed[f.Ent] = true
		}
	}
	keep := map[sem.EntityID]bool{}
	if p.Entry != nil {
		keep[p.Entry.Ent] = true
	}
	for ent := range changed {
		keep[ent] = true
	}
	for _, f := range fs {
		for _, b := range f.Blocks {
			for _, in := range b.Insts {
				if changed[in.Ent] {
					keep[f.Ent] = true
				}
			}
		}
	}
	types := map[sem.EntityID]bool{}
	for i := range p.R.Entities {
		if id := sem.EntityID(i); p.R.Entity(id).Kind == sem.EntType {
			types[id] = true
		}
	}
	return &mirreach.Reachability{Funcs: keep, Types: types}
}

func TestFocusedEmitMissesUnreachedDamage(t *testing.T) {
	base := analyzeFixture(t, fixtureFile("adt"))
	m := newMutator(base)
	p := cloneProgram(base)
	idx := -1
	for i, f := range p.Funcs {
		if f != p.Entry && f.Ent != 0 && len(f.Blocks) > 0 && len(f.Blocks[0].Insts) > 0 && len(f.Blocks[0].Insts[0].Args) > 0 {
			idx = i
			break
		}
	}
	if idx < 0 {
		t.Fatal("no function to damage")
	}
	f := m.ownFunc(p, idx)
	f.Locals = nil
	if got := emitMutant(p, nil, false); got == "" {
		t.Fatal("full emit did not notice the damage")
	}
	m.shared[f] = true
	if got := emitMutant(p, m, true); got != "" {
		t.Fatalf("focused emit reached a function nothing named: %s", got)
	}
}
