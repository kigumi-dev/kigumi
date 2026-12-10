package sem

import (
	"slices"

	"kigumi/internal/compiler/syntax"
)

// wrappedRetRefs collects the borrows a return type holds inside Option, Result or a tuple.
type wrappedRetRefs struct {
	untagged syntax.NodeID
	tagged   []EntityID
	taggedAt syntax.NodeID
}

func (w *wrappedRetRefs) note(n syntax.NodeID, lt EntityID) {
	switch {
	case lt == 0 && w.untagged == 0:
		w.untagged = n
	case lt != 0 && !slices.Contains(w.tagged, lt):
		w.tagged = append(w.tagged, lt)
		w.taggedAt = n
	}
}

// settleWrappedReturn gives the borrows inside a returned Option, Result or tuple one lifetime: the tagged one, else
// the one a bare `&T` return would elide to.
func (r *Result) settleWrappedReturn(f FileID, id EntityID, selfType TypeID, params []EntityID, cand EntityID, refs *wrappedRetRefs) {
	info := r.Fn(id)
	if len(refs.tagged) > 1 {
		r.errAt(f, refs.taggedAt, cLifetimeMultiArg)
		return
	}
	if len(refs.tagged) == 1 && info.RetLifetime == 0 {
		info.RetLifetime = refs.tagged[0]
	}
	if refs.untagged == 0 {
		return
	}
	if cand == 0 && info.RetLifetime == 0 {
		cand = r.elidedRefLifetime(id, selfType, params)
	}
	switch {
	case cand == 0 && info.RetLifetime == 0:
		r.errAt(f, refs.untagged, cLifetimeReturnAnnot)
	case info.RetLifetime == 0:
		info.RetLifetime = cand
	case cand != info.RetLifetime:
		r.errAt(f, refs.untagged, cLifetimeMultiArg)
	}
}
