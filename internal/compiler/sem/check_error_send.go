package sem

import "kigumi/internal/compiler/syntax"

// checkErrorSend judges every box into Error, every `?` that boxes one and every `E: Error` argument once captures are
// final: a closure gains its context providers' captures after inference, so a type holding one is Send or not only here.
func (r *Result) checkErrorSend() {
	errT := r.Types.errorType()
	for f := range r.Files {
		fi := r.Files[f]
		for n, co := range fi.Coerce {
			for _, s := range co.Steps {
				switch s.Kind {
				case CoExistential:
					r.requireErrorSend(FileID(f), n, co.From, s.To)
				case CoLendExistential:
					r.requireErrorSend(FileID(f), n, r.Types.Node(co.From).Elem, r.Types.Node(s.To).Elem)
				}
			}
		}
		for n, call := range fi.Calls {
			if call.Kind == CallTry && len(call.Inst) == 1 {
				r.requireErrorSend(FileID(f), n, call.Inst[0], errT)
			}
		}
	}
	for _, a := range r.thread.errorArgs {
		r.requireErrorSend(a.file, a.node, a.arg, a.bound)
	}
}

func (r *Result) requireErrorSend(f FileID, n syntax.NodeID, from, to TypeID) {
	if from == TyPoison || !r.isErrorIface(to) || r.Types.ContainsVar(from) || r.isSend(from) || r.hasErrorAt(f, n) {
		return
	}
	r.errAt(f, n, cErrorNotSend, from)
}
