package sem

import "kigumi/internal/compiler/syntax"

// arrayTypeKey is the array type's lang item and internal entity name; source spells the type `[T; N]` only.
const arrayTypeKey = "FixedArray"

// collectArrayType declares the prelude's `[T; const N: usize]` without binding a name, so only the
// bracket syntax reaches it.
func (r *Result) collectArrayType(f FileID, d syntax.NodeID) {
	t := r.tree(f)
	s := typeDecl(t, d)
	pkg := r.packageOf(f)
	if r.Packages[pkg].Path != "std/prelude" || r.langItems[arrayTypeKey] != 0 {
		r.errAt(f, d, cArrayTypeDecl)
		return
	}
	id := r.newEntity(Entity{Kind: EntType, Name: arrayTypeKey, Pkg: pkg, File: f, Node: d, Tok: s.Name, Vis: r.resolveVis(f, s.Vis, pkg), Flags: EfStd})
	r.Entities[id].Detail = r.addTypeDecl(TypeDeclInfo{Form: FormOpaque, Members: map[string]OverloadSetID{}, Ops: map[string]OverloadSetID{}, Home: pkg})
	r.Files[f].Defs[d] = id
	r.langItems[arrayTypeKey] = id
}

// DisplayName is an entity's name as source spells it, for hover, docs and schema text.
func (r *Result) DisplayName(id EntityID) string { return r.entityName(id) }
