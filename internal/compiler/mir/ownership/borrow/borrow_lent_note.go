package borrow

import (
	"strings"

	"kigumi/internal/compiler/syntax"
)

// lentForCall words the note on a borrow the checker inserted for an argument written without `&`: a conflict inside
// the call points at the call, any other one says at the argument that the call takes it by `&`.
func (c *borrowCheck) lentForCall(n, note syntax.NodeID, msg string) (syntax.NodeID, string) {
	call, callee, ok := c.p.R.InsertedBorrow(c.f.File, note)
	if !ok {
		return note, msg
	}
	what := "this call"
	if callee != "" {
		what = "the call to `" + callee + "`"
	}
	t := c.p.R.Tree(c.f.File)
	if at, in := t.Span(n), t.Span(call); call == n || at.Start < in.Start || at.End > in.End {
		return note, strings.Replace(msg, " is borrowed here", " is borrowed here: "+what+" takes it by `&`", 1)
	}
	return call, strings.Replace(msg, " is borrowed here", " is borrowed for "+what, 1)
}
