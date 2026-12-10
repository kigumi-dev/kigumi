package hir

import (
	"kigumi/internal/compiler/sem"
	"kigumi/internal/compiler/syntax"
)

// LowerCopying lowers top again with the arguments in copied lent through a temporary copy instead of in place, and
// returns its HIR with that of every closure inside it, by entity.
func LowerCopying(r *sem.Result, top sem.EntityID, copied map[syntax.NodeID]bool) (*Func, map[sem.EntityID]*Func) {
	closures := map[sem.EntityID]*Func{}
	return lower(r, top, copied, closures), closures
}
