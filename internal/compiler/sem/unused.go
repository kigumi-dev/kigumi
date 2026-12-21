package sem

import (
	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/diag"
	"kigumi/internal/lang/token"
)

// reportUnused warns about imports no body referenced. It stays silent until
// bodies are checked, since only body checking marks imports as used.
func (r *Result) reportUnused() {
	if !r.bodiesChecked {
		return
	}
	fixes := map[importFixKey]diag.Fix{}
	for id := 1; id < len(r.Entities); id++ {
		e := &r.Entities[id]
		if !r.importUnused(e) {
			continue
		}
		fix := r.importFixFor(e.File, e.Node, fixes)
		r.errFix(e.File, e.Node, fix, cImportUnused, e.Name)
	}
}

type importFixKey struct {
	file FileID
	decl syntax.NodeID
}

func (r *Result) importUnused(e *Entity) bool {
	return e.Kind == EntImport && e.Flags&(EfUsed|EfReexport|EfPoison) == 0 && !(r.lazyPkg != nil && r.lazyPkg[e.Pkg] && r.namedOutside(e.File, e.Name))
}

func (r *Result) importFixFor(f FileID, node syntax.NodeID, cache map[importFixKey]diag.Fix) diag.Fix {
	t := r.Files[f].Tree
	sp := t.Span(node)
	for v := range t.List(t.Root).Views() {
		if !v.Is(syntax.ImportDecl) || v.Span().Start > sp.Start || sp.End > v.Span().End {
			continue
		}
		key := importFixKey{file: f, decl: v.ID()}
		if fix, ok := cache[key]; ok {
			return fix
		}
		fix := r.importDeclFix(f, v)
		cache[key] = fix
		return fix
	}
	return r.removeImportDecl(f, node)
}

func (r *Result) importDeclFix(f FileID, decl syntax.View) diag.Fix {
	t := r.Files[f].Tree
	text := string(t.File.Src)
	binding := decl.AsImportDecl().Binding()
	if binding.Kind() != syntax.List {
		return r.removeImportDecl(f, decl.ID())
	}
	list := binding.AsList()
	var unused []token.Span
	kept := 0
	for i := range list.Len() {
		item := t.View(list.ItemID(i))
		if r.importItemUnused(f, item) {
			unused = append(unused, item.Span())
			continue
		}
		kept++
	}
	if kept == 0 {
		return r.removeImportDecl(f, decl.ID())
	}
	open, close := braceInterior(text, decl.Span())
	if open < 0 {
		return r.removeImportDecl(f, decl.ID())
	}
	return diag.Fix{
		Title:   "Remove unused import",
		Loc:     diag.At(t.File, token.Span{Start: token.Pos(open), End: token.Pos(close)}),
		NewText: pruneImportList(t, text, list, open, close, unused),
	}
}

func (r *Result) importItemUnused(f FileID, item syntax.View) bool {
	node := item.ID()
	if item.Kind() == syntax.ImportAlias {
		node = item.AsImportAlias().Alias().ID()
	}
	defs := r.Files[f].Defs
	if int(node) >= len(defs) {
		return false
	}
	id := defs[node]
	if id == 0 || int(id) >= len(r.Entities) {
		return false
	}
	return r.importUnused(&r.Entities[id])
}
