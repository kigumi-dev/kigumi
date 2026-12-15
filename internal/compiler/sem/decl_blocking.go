package sem

import "kigumi/internal/compiler/syntax"

// resolveBlocking reads `@blocking` on a declaration; only an extern function may carry it.
func (r *Result) resolveBlocking(f FileID, attrs syntax.NodeID, allow bool) bool {
	if attrs == 0 {
		return false
	}
	t := r.tree(f)
	seen := false
	for a := range t.List(attrs).IDs() {
		if t.Kind(a) != syntax.Attr {
			continue
		}
		attr := t.View(a).AsAttr()
		if attr.Path().Len() != 1 || attr.Path().Join(".") != "blocking" {
			continue
		}
		switch {
		case !allow:
			r.errAt(f, a, cBlockingBadTarget)
		case seen:
			r.errAt(f, a, cAttrDuplicate, "blocking")
		case attr.Args().Len() != 0:
			r.errAt(f, a, cBlockingBadArg)
		default:
			seen = true
		}
	}
	return seen
}
