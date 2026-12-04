package printer

import "kigumi/internal/compiler/syntax"

// PrintType renders the type node id on one line in canonical form, without comments.
func PrintType(t *syntax.Tree, id syntax.NodeID) string {
	pr := &printer{t: t, cm: newComments(t)}
	pr.indexDelimiters()
	pr.typ(id)
	return pr.sb.String()
}
