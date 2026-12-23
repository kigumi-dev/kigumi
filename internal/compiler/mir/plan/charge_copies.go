package plan

import "kigumi/internal/compiler/sem"

// sem settled the effect summaries before RC planned any of these copies.
func (p *planner) chargeCopies() {
	var sites []sem.CopySite
	for _, f := range p.Funcs {
		if !p.charged(f) {
			continue
		}
		for _, blk := range f.Blocks {
			for _, in := range blk.Insts {
				if !p.AllocCopy(f, in) {
					continue
				}
				sites = append(sites, p.CopySite(f, in))
			}
		}
	}
	p.R.ChargeCopies(p.chargeGenerics(sites))
}
