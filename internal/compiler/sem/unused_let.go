package sem

import (
	"kigumi/internal/lang/diag"
)

type unresolvedKey struct {
	file FileID
	name string
}

func (r *Result) noteUnresolved(f FileID, name string) {
	if r.unresolvedNames == nil {
		r.unresolvedNames = map[unresolvedKey]bool{}
	}
	r.unresolvedNames[unresolvedKey{f, name}] = true
}

func (c *checker) noteLetBinding(id EntityID) {
	if c.r.Entities[id].Name != "_" {
		c.r.letBindings = append(c.r.letBindings, id)
	}
}

// reportUnusedLets rejects a `let` binding of a `T!` that is never read, as an expression statement is.
// It runs after every body: a script local can be read by a function checked later.
func (r *Result) reportUnusedLets() {
	if !r.bodiesChecked {
		return
	}
	for _, id := range r.letBindings {
		e := &r.Entities[id]
		if e.Flags&(EfUsed|EfPoison) != 0 || r.unresolvedNames[unresolvedKey{e.File, e.Name}] || r.sessionBinding(id) {
			continue
		}
		if _, _, ok := r.Types.IsResult(e.Type); !ok {
			continue
		}
		span := r.Files[e.File].span(e.Node)
		fix := diag.Fix{Title: "Discard with `_`", Loc: r.loc(e.File, span), NewText: "_"}
		if d, ok := r.diagAt(e.File, e.Node, cUnusedResult, e.Type); ok {
			d.Help = append(d.Help, "a `let` is discarded only by `let _ = ...`; a name such as `_r` still holds the result")
			d.Fixes = append(d.Fixes, fix)
			r.emitDiag(e.File, d)
		}
	}
}
