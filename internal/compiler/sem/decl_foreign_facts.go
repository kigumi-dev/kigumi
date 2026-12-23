package sem

import "kigumi/internal/compiler/syntax"

// resolveForeignFacts reads `@blocking` and `@alloc(none)`, the facts an extern fn states because it has no body to infer them from.
func (r *Result) resolveForeignFacts(f FileID, attrs syntax.NodeID, allow bool) (blocking, allocNone bool) {
	if attrs == 0 {
		return false, false
	}
	t := r.tree(f)
	for a := range t.List(attrs).IDs() {
		if t.Kind(a) != syntax.Attr {
			continue
		}
		attr := t.View(a).AsAttr()
		if attr.Path().Len() != 1 {
			continue
		}
		switch name := attr.Path().Join("."); {
		case name == "blocking":
			switch {
			case !allow:
				r.errAt(f, a, cBlockingBadTarget)
			case blocking:
				r.errAt(f, a, cAttrDuplicate, "blocking")
			case attr.Args().Len() != 0:
				r.errAt(f, a, cBlockingBadArg)
			default:
				blocking = true
			}
		case name == "alloc":
			switch {
			case !allow:
				r.errAt(f, a, cAllocAttrBadTarget)
			case allocNone:
				r.errAt(f, a, cAttrDuplicate, "alloc")
			case attr.Args().Len() != 1 || attr.Args().At(0).Tok().Text() != "none":
				r.errAt(f, a, cAllocAttrBadArg)
			default:
				allocNone = true
			}
		}
	}
	return blocking, allocNone
}

// resolveBlockFacts reads the attributes of an `extern` block: `@alloc(none)` and `@blocking` stand for every fn in it.
// An `export` block (allow false) takes none.
func (r *Result) resolveBlockFacts(f FileID, attrs syntax.ListView, allow bool) (blocking, allocNone bool) {
	if !attrs.Valid() || attrs.Len() == 0 {
		return false, false
	}
	t := r.tree(f)
	for a := range attrs.IDs() {
		if t.Kind(a) != syntax.Attr {
			r.errAt(f, a, cAttrWrongTarget)
			continue
		}
		name := t.View(a).AsAttr().Path().Join(".")
		switch {
		case !allow:
			r.errAt(f, a, cBlockAttrBadTarget, name, "the functions of an `export` block have bodies, so their facts are inferred")
		case name != "alloc" && name != "blocking":
			r.errAt(f, a, cBlockAttrBadTarget, name, "an `extern` block takes only `@alloc(none)` and `@blocking`, which apply to every function in it")
		}
	}
	if !allow {
		return false, false
	}
	return r.resolveForeignFacts(f, attrs.ID(), allow)
}
