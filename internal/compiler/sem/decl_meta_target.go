package sem

import "kigumi/internal/compiler/syntax"

func (r *Result) schemaTarget(head EntityID) string {
	n := r.Types.Node(r.Types.Node(r.Fn(head).Sig).Elem)
	return r.typeDecl(n.Ent).SchemaTarget
}

func (r *Result) schemaError(f FileID, n syntax.NodeID, code Code, help string, args ...any) {
	if d, ok := r.diagAt(f, n, code, args...); ok {
		r.emitDiag(f, d.WithHelp(help))
	}
}

func (r *Result) rejectMetadataAttrs(f FileID, attrs syntax.NodeID, position string) {
	t := r.tree(f)
	for a := range t.List(attrs).IDs() {
		if t.Kind(a) != syntax.Attr {
			continue
		}
		path := t.View(a).AsAttr().Path()
		if path.Len() > 1 {
			r.schemaError(f, a, cMetadataUnsupportedTarget, "attach metadata to a concrete type or function, a field, a parameter, or a variant", path.Join("."), position)
		}
	}
}

func (r *Result) rejectProvides(f FileID, a syntax.NodeID) {
	r.schemaError(f, a, cProvidesWrongTarget, "attach `@provides(key)` to a concrete type with a field named for the context key")
}

func (r *Result) rejectDeclarationAttrs(f FileID, attrs syntax.NodeID, position string, iface bool) {
	r.rejectMetadataAttrs(f, attrs, position)
	t := r.tree(f)
	for a := range t.List(attrs).IDs() {
		if t.Kind(a) != syntax.Attr {
			continue
		}
		path := t.View(a).AsAttr().Path()
		if path.Len() != 1 {
			continue
		}
		switch name := path.Join("."); name {
		case "schema":
			r.errAt(f, a, cSchemaWrongTarget)
		case "impl":
			r.errAt(f, a, cAttrWrongTarget)
		case "provides":
			r.rejectProvides(f, a)
		case "linkName", "section", "blocking", "alloc":
		case "derivable":
			if !iface {
				r.errAt(f, a, cAttrUnknown, name)
			}
		default:
			r.errAt(f, a, cAttrUnknown, name)
		}
	}
}

func (r *Result) schemaInvalid(head EntityID) bool {
	n := r.Types.Node(r.Types.Node(r.Fn(head).Sig).Elem)
	return r.typeDecl(n.Ent).SchemaInvalid
}
