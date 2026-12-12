package sem

import "kigumi/internal/compiler/syntax"

type writtenArgs struct {
	f    FileID
	n    syntax.NodeID
	host EntityID
	args []TypeID
}

// Deferred until the declarations it names are resolved.
func (r *Result) noteWrittenArgs(f FileID, n syntax.NodeID, host EntityID, args []TypeID, before int) {
	s := &r.borrowArgs
	if s.borrowErrs != before {
		return
	}
	w := writtenArgs{f, n, host, args}
	if !s.settled {
		s.pending = append(s.pending, w)
		return
	}
	r.checkWrittenArgs(w)
}

func (r *Result) settleWrittenArgs() {
	s := &r.borrowArgs
	s.settled = true
	for _, w := range s.pending {
		r.checkWrittenArgs(w)
	}
	s.pending = nil
}

func (r *Result) checkWrittenArgs(w writtenArgs) {
	if hit := r.holdingArg(w.host, w.args); hit.host != 0 {
		r.errBorrowArg(w.f, w.n, cBorrowTypeArg, hit)
	}
}
