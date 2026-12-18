package sem

import "kigumi/internal/compiler/syntax"

func preferFixed(c *checker, ms []EntityID) []EntityID {
	var fixed []EntityID
	for _, m := range ms {
		if c.r.Types.Node(c.r.Fn(m).Sig).Flags&fnVariadic == 0 {
			fixed = append(fixed, m)
		}
	}
	if len(fixed) > 0 {
		return fixed
	}
	return ms
}

func (c *checker) typesText(types []TypeID) string {
	out := ""
	for i, t := range types {
		if i > 0 {
			out += ", "
		}
		out += c.r.TypeString(c.vars.defaulted(t))
	}
	return out
}

func (c *checker) sigList(ms []EntityID) string {
	out := ""
	for i, m := range ms {
		if i > 0 {
			out += ", "
		}
		out += "`" + c.r.TypeString(c.r.Fn(m).Sig) + "`"
	}
	return out
}

func (c *checker) errOverloadAmbiguous(n syntax.NodeID, name string, candidates []EntityID, argc int) {
	d, ok := c.r.diagAt(c.f, n, cOverloadAmbiguous, name, c.sigList(candidates))
	if !ok {
		return
	}
	same := true
	differentProviders := false
	for _, candidate := range candidates[1:] {
		same = same && c.r.sameParams(candidates[0], candidate)
		differentProviders = differentProviders || c.r.Entity(candidate).Pkg != c.r.Entity(candidates[0]).Pkg
	}
	help := "give the conflicting declarations distinct names"
	if differentProviders {
		help = "keep only the intended provider import, or " + help
	}
	if argc != 0 && !same {
		help = "annotate the arguments to select an overload, or " + help
	}
	d.Help = []string{help}
	for _, candidate := range candidates {
		e := c.r.Entity(candidate)
		provider := c.r.Packages[e.Pkg].Path
		d = c.r.noteDecl(d, Binding{Ent: candidate}, "candidate from `"+provider+"`: `"+c.r.TypeString(c.r.Fn(candidate).Sig)+"`")
	}
	c.r.emitDiag(c.f, d)
}
