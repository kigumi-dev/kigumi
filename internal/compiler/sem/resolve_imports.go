package sem

import (
	"slices"
	"strings"

	"kigumi/internal/compiler/syntax"
)

func (r *Result) resolveImports() {
	if !r.userPass() {
		r.stdImportGraph = r.buildStdImportGraph()
	}
	r.importEdges = append(r.importEdges, make([][]PackageID, len(r.Packages)-len(r.importEdges))...)
	for id := r.loPkg(); id < len(r.Packages); id++ {
		for _, f := range r.Packages[id].Files {
			for _, d := range r.topDecls(f) {
				if r.tree(f).Kind(d) == syntax.ImportDecl {
					r.resolveImport(f, d)
				}
			}
		}
	}
	r.resolveReexports()
	r.buildPackageGraph()
}

func (r *Result) resolveImport(f FileID, d syntax.NodeID) {
	t := r.tree(f)
	s := importDecl(t, d)
	from := r.packageOf(f)
	origPath := pathText(t, s.Path, "/")
	path := r.translateImport(from, origPath)
	target, ok := r.pathIndex[path]
	blockCode, offendingPath, platformBlocked := r.platformAvailability(from, path)
	artifactOffender, artifactBlocked := r.artifactAvailability(from, path)
	switch {
	case !ok:
		r.packageNotFound(f, t, s, origPath)
		return
	case path == "std/prelude":
		r.errAt(f, s.Path, cImportPreludeExplicit)
		return
	case target == from:
		r.errAt(f, s.Path, cImportSelf, origPath)
		return
	case r.Packages[target].HasScript:
		r.errAt(f, s.Path, cImportEntryPackage, origPath)
		return
	case platformBlocked:
		r.errAt(f, s.Path, blockCode, offendingPath)
		r.markImportFailed(f, t, s)
		return
	case artifactBlocked:
		r.errAt(f, s.Path, cArtifactAvailability, artifactOffender, r.artifactName)
		r.markImportFailed(f, t, s)
		return
	}
	r.importEdges[from] = append(r.importEdges[from], target)
	vis := Visibility{Level: VisPrivate, Scope: from}
	reexport := s.Vis != 0
	if reexport {
		vis = r.resolveVis(f, s.Vis, from)
	}
	if t.Kind(s.Binding) == syntax.List {
		for n := range t.List(s.Binding).IDs() {
			if t.Kind(n) == syntax.ImportAlias {
				ia := t.View(n).AsImportAlias()
				orig, alias := ia.Name().ID(), ia.Alias().ID()
				r.bindImport(f, alias, from, target, ia.Alias().Name().Text(), vis, reexport, true, ia.Name().Name().Text(), orig)
				continue
			}
			r.bindImport(f, n, from, target, t.View(n).Tok().Text(), vis, reexport, true, "", 0)
		}
		return
	}
	r.bindImport(f, s.Binding, from, target, t.View(s.Binding).Tok().Text(), vis, reexport, false, "", 0)
}

// translateImport resolves an import path through the source package's
// own-module alias map: a dependency imported under an alias can still spell
// its internal imports with its real module name.
func (r *Result) translateImport(from PackageID, path string) string {
	for real, alias := range r.Packages[from].ImportPrefixes {
		if path == real {
			return alias
		}
		if rest, ok := strings.CutPrefix(path, real+"/"); ok {
			return alias + "/" + rest
		}
	}
	return path
}

// origName/origNode name the pre-`as` identifier of a renamed selected
// import; empty/zero for every other import.
func (r *Result) bindImport(f FileID, node syntax.NodeID, from, target PackageID, name string, vis Visibility, reexport, selected bool, origName string, origNode syntax.NodeID) {
	if r.lookupUniverse(name) != 0 || r.lookupPrelude(name) != 0 {
		r.errAt(f, node, cImportPreludeName, name)
		return
	}
	if r.Packages[from].Entry != 0 && slices.Contains(r.entryOnlyNames(), name) {
		r.errAt(f, node, cEntryNameRedeclared, name)
		return
	}
	if r.streamScopeConflict(from, name) {
		r.errAt(f, node, cStreamNameRedeclared, name)
		return
	}
	e := Entity{Kind: EntImport, Name: name, Pkg: from, File: f, Node: node, Tok: r.tree(f).View(node).Tok().Index(), Vis: vis}
	if reexport {
		e.Flags |= EfReexport
	}
	if !selected {
		e.Target = r.pkgEntity[target]
	}
	id := r.newEntity(e)
	r.Files[f].Defs[node] = id
	if r.Files[f].Imported == nil {
		r.Files[f].Imported = map[PackageID]EntityID{}
	}
	if _, seen := r.Files[f].Imported[target]; !seen {
		r.Files[f].Imported[target] = id
	}
	if prev, dup := r.define(r.fileScopes[f], name, Binding{Ent: id}); dup {
		r.errNote(f, node, prev, "`"+name+"` was bound here", cImportConflict, name)
		r.Entities[id].Flags |= EfPoison
		return
	}
	if prev, clash := r.Scopes[r.Packages[from].Scope].Names[name]; clash && !reexport {
		r.errNote(f, node, prev, "`"+name+"` is declared here", cImportConflict, name)
		r.Entities[id].Flags |= EfPoison
		return
	}
	switch {
	case selected:
		if origName == "" {
			origName = name
		}
		r.pendingImports = append(r.pendingImports, pendingImport{ent: id, target: target, origName: origName, origNode: origNode})
	case reexport:
		r.publishReexport(id)
	}
}

type pendingImport struct {
	ent    EntityID
	target PackageID
	// name resolveSelected looks up in the target package's scope.
	origName string
	// non-zero only for a renamed import, so hover/go-to-definition on the
	// pre-`as` identifier also resolves.
	origNode syntax.NodeID
}

func (r *Result) resolveSelected(p pendingImport) (done bool) {
	e := &r.Entities[p.ent]
	b, ok := r.Scopes[r.Packages[p.target].Scope].Names[p.origName]
	if !ok || (b.Ent != 0 && r.poisoned(b.Ent)) {
		if !ok {
			node := e.Node
			if p.origNode != 0 {
				node = p.origNode
			}
			r.errUnresolvedMember(e.File, node, p.target, p.origName)
		}
		e.Flags |= EfPoison
		return true
	}
	if r.hasPendingReexport(p.target, p.origName) {
		return false
	}
	if b.Set != 0 {
		set := &r.Overloads[b.Set]
		e.Target = set.Members[0]
		e.Detail = uint32(b.Set)
		for _, m := range set.Members {
			if !r.useEntity(e.File, e.Node, m) {
				e.Flags |= EfPoison
			}
		}
	} else {
		e.Target = r.resolveAlias(b.Ent)
		if !r.useEntity(e.File, e.Node, e.Target) {
			e.Flags |= EfPoison
		}
	}
	if p.origNode != 0 {
		r.Files[e.File].Uses[p.origNode] = e.Target
	}
	return true
}

func (r *Result) resolveAlias(id EntityID) EntityID {
	for id != 0 && r.Entities[id].Kind == EntImport && r.Entities[id].Target != 0 &&
		r.Entities[r.Entities[id].Target].Kind != EntPackage {
		id = r.Entities[id].Target
	}
	return id
}

func (r *Result) lookupPrelude(name string) EntityID {
	if b, ok := r.Scopes[r.prelude].Names[name]; ok {
		return b.Ent
	}
	return 0
}
