package lsp

import (
	"strings"

	"kigumi/internal/compiler/sem"
	"kigumi/internal/compiler/syntax"
)

// hoverText shows a declaration as written in its source, followed by its
// doc comment; entities without source fall back to describe.
func hoverText(res *sem.Result, ent sem.EntityID, at sem.TypeID) string {
	code, doc := describe(res, ent, at), ""
	if e := res.Entity(ent); e.File != 0 {
		t := res.Tree(e.File)
		if head := syntax.DeclHead(t, e.Node); head != "" {
			code = head
		}
		doc = syntax.DocText(t, e.Node)
	}
	out := "```kigumi\n" + code + "\n```"
	if doc != "" {
		out += "\n\n" + doc
	}
	if req := ctxRequiresText(res, ent); req != "" {
		out += "\n\n" + req
	}
	return out
}

// definedValueHover shows `.value`, a defined type's package-private
// representation projection, rather than ent's own declaration.
func definedValueHover(res *sem.Result, ent sem.EntityID, at sem.TypeID) string {
	name := res.Entity(ent).Name
	return "```kigumi\n" + name + ".value: " + res.TypeString(at) + "\n```\n\npackage-private representation of `" + name + "`"
}

// isDefinedValueMember reports whether n is a defined type's `.value`
// projection, not a package-qualified type name that happens to resolve to ent.
func isDefinedValueMember(res *sem.Result, t *syntax.Tree, info *sem.FileInfo, n syntax.NodeID, ent sem.EntityID) bool {
	m := t.View(n).AsMember()
	if m.Member().Text() != "value" {
		return false
	}
	ty := info.Types[m.Base().ID()]
	for ty != 0 {
		nd := res.Types.Node(ty)
		switch nd.Kind {
		case sem.KRef, sem.KPtr:
			ty = nd.Elem
		case sem.KNamed:
			return nd.Ent == ent
		default:
			return false
		}
	}
	return false
}

// ctxRequiresText lists a function's inferred context requirement, as
// canonical `package.name` per key.
func ctxRequiresText(res *sem.Result, ent sem.EntityID) string {
	if res.Entity(ent).Kind != sem.EntFn {
		return ""
	}
	keys := res.Fn(ent).CtxRequires
	if len(keys) == 0 {
		return ""
	}
	names := make([]string, len(keys))
	for i, k := range keys {
		ke := res.Entity(k)
		names[i] = res.Packages[ke.Pkg].Path + "." + ke.Name
	}
	return "requires: " + strings.Join(names, ", ")
}

// describe renders an entity as `kind name: type`.
func describe(res *sem.Result, ent sem.EntityID, at sem.TypeID) string {
	e := res.Entity(ent)
	switch e.Kind {
	case sem.EntFn:
		name := e.Name
		if owner := res.Fn(ent).Owner; owner != 0 {
			name = res.DisplayName(owner) + "." + name
			if pat := res.Fn(ent).RecvPattern; pat != 0 {
				name = res.TypeString(pat) + "." + e.Name
			}
		}
		sig := res.TypeString(res.Fn(ent).Sig)
		i := strings.Index(sig, "fn")
		if i < 0 {
			// A poisoned or unresolved function has no signature (`<none>`),
			// so there is no `fn` marker to splice the name into.
			return "fn " + name
		}
		return sig[:i] + "fn " + name + sig[i+2:]
	case sem.EntType, sem.EntAlias, sem.EntInterface:
		return e.Kind.String() + " " + res.DisplayName(ent)
	case sem.EntPackage, sem.EntImport:
		return "package " + e.Name
	case sem.EntVariant:
		return "variant " + res.Entity(e.Parent).Name + "." + e.Name
	case sem.EntField:
		if typ := declaredType(res, e); typ != "" {
			return "field " + e.Name + ": " + typ
		}
		return "field " + e.Name + ": " + res.TypeString(e.Type)
	}
	if at == 0 && e.Kind == sem.EntParam && e.Type != 0 {
		return e.Kind.String() + " " + e.Name + ": " + res.ParamTypeString(ent)
	}
	if at == 0 {
		at = e.Type
	}
	if at == 0 {
		return e.Kind.String() + " " + e.Name
	}
	return e.Kind.String() + " " + e.Name + ": " + res.TypeString(at)
}
