package sem

import "kigumi/internal/compiler/syntax"

// metaAttrs resolves the dotted metadata attributes of a declaration or
// parameter (e.g. `@web.get("/x")`).
func (r *Result) metaAttrs(f FileID, list syntax.NodeID, onType bool, target string) []MetaRef {
	if list == 0 {
		return nil
	}
	t := r.tree(f)
	var dotted []syntax.NodeID
	for a := range t.List(list).IDs() {
		if t.Kind(a) == syntax.UnsafeGuarantee {
			continue
		}
		path := t.View(a).AsAttr().Path()
		switch name := path.Join("."); {
		case path.Len() > 1:
			dotted = append(dotted, a)
		case name == "impl":
			if !onType {
				r.errAt(f, a, cAttrWrongTarget)
			}
		case name == "linkName" || name == "section" || name == "blocking":
			// Target and argument validation is resolveLinkSection's job.
		case name == "provides":
			if !onType {
				r.errAt(f, a, cAttrWrongTarget)
			}
		case name == "schema":
			if !onType {
				r.errAt(f, a, cSchemaWrongTarget)
			}
		default:
			r.errAt(f, a, cAttrUnknown, name)
		}
	}
	if len(dotted) == 0 {
		return nil
	}
	return r.checkSchemas(f, r.resolveMetadata(f, t.AddList(syntax.Metadata, t.View(dotted[0]).Tok().Index(), dotted)), target)
}

func (r *Result) rejectAttrs(f FileID, list syntax.NodeID) {
	if list == 0 {
		return
	}
	t := r.tree(f)
	for a := range t.List(list).IDs() {
		if t.Kind(a) == syntax.UnsafeGuarantee {
			continue
		}
		name := t.View(a).AsAttr().Path().Join(".")
		switch name {
		case "impl", "provides":
			r.errAt(f, a, cAttrWrongTarget)
		case "derivable":
			// declareNominalAttrs already applied this.
		default:
			r.errAt(f, a, cAttrUnknown, name)
		}
	}
}

func (r *Result) resolveMetadata(f FileID, meta syntax.NodeID) []MetaRef {
	if meta == 0 {
		return nil
	}
	t := r.tree(f)
	var out []MetaRef
	for item := range t.List(meta).IDs() {
		mi := t.View(item).AsMetaItem()
		path := mi.Path().ID()
		head := r.resolveValueName(f, r.fileScopes[f], path)
		ref := MetaRef{Head: head, Node: item, Unresolved: head == 0}
		for a := range mi.Args().IDs() {
			if v, ok := r.evalConst(f, a); ok {
				lit, _ := v.literal()
				ref.Args = append(ref.Args, lit)
			}
		}
		if head != 0 {
			r.Files[f].Uses[item] = head
		}
		out = append(out, ref)
	}
	return out
}
