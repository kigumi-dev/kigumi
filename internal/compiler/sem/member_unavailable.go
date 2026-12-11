package sem

import (
	"strings"

	"kigumi/internal/compiler/syntax"
)

// DeclaredNames lists the names a file declares at the top level, and its methods as `Type.name`.
func DeclaredNames(t *syntax.Tree) []string {
	var out []string
	add := func(tok uint32) { out = append(out, t.TokText(tok)) }
	for _, d := range t.List(t.Root).AppendIDs(nil) {
		switch t.Kind(d) {
		case syntax.FnDecl:
			s := fnDecl(t, d)
			if s.Recv == 0 {
				add(s.Name)
			} else {
				out = append(out, syntax.RecvOwner(t.View(s.Recv).AsTypeExpr())+"."+t.TokText(s.Name))
			}
		case syntax.TypeDecl:
			add(typeDecl(t, d).Name)
		case syntax.InterfaceDecl:
			add(ifaceDecl(t, d).Name)
		case syntax.ConstDecl:
			add(constDecl(t, d).Name)
		}
	}
	return out
}

// errUnresolvedMember reports a package member that is not declared; a std
// member declared only for other targets also gets the target in a help line.
func (r *Result) errUnresolvedMember(f FileID, n syntax.NodeID, pkg PackageID, name string) {
	d, ok := r.diagAt(f, n, cUnresolvedMember, r.Packages[pkg].Path, name)
	if !ok {
		return
	}
	if lookup := r.Packages[pkg].Unavailable; lookup != nil {
		if help := lookup(name); help != "" {
			d.Help = []string{help}
		}
	}
	r.emitDiag(f, d)
}

// errMissingMember reports `owner` without a member `name`, adding the target
// help when std declares that member only for other targets.
func (c *checker) errMissingMember(n syntax.NodeID, owner EntityID, name string, candidates []string, args ...any) {
	help := ""
	if owner != 0 {
		e := &c.r.Entities[owner]
		if lookup := c.r.Packages[e.Pkg].Unavailable; lookup != nil {
			help = lookup(c.r.entityName(owner) + "." + name)
		}
		if help == "" && e.Kind == EntType {
			help = c.variantsHelp(owner)
		}
		if help == "" {
			help = narrowedViewHelp[c.r.Packages[e.Pkg].Path+"."+e.Name]
		}
	}
	c.errSuggestHelp(n, cMemberNotFound, name, candidates, help, args...)
}

// narrowedViewHelp points a user of a deliberately narrowed std view at the full type that owns the missing member.
var narrowedViewHelp = map[string]string{
	"std/fs.ReadFiles": "a `ReadFiles` comes from `Files.readOnly()` and has only the read methods; the write methods live on `Files`",
}

func (m *Module) offTargetHelp(path string) string {
	if m == nil {
		return ""
	}
	return m.OffTarget[path]
}

// variantsHelp lists the variants of an enum, so a mistyped variant shows the valid ones.
func (c *checker) variantsHelp(owner EntityID) string {
	vs := c.r.typeDecl(owner).Variants
	if len(vs) == 0 {
		return ""
	}
	names := make([]string, len(vs))
	for i, v := range vs {
		names[i] = c.r.Entities[v].Name
	}
	return "`" + c.r.Entities[owner].Name + "` has the variants " + strings.Join(names, ", ")
}
