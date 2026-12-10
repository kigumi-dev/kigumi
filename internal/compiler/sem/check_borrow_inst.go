package sem

import "kigumi/internal/compiler/syntax"

// checkBorrowInst rejects a call whose own type parameter would take an Option, Result or tuple carrying a borrow:
// a type parameter never holds a borrow, so the callee could keep or drop it as an owned value.
func (r *Result) checkBorrowInst(f FileID, n syntax.NodeID, call CallInfo) {
	switch call.Kind {
	case CallFn, CallMethod, CallAssoc, CallFnItem:
	default:
		return
	}
	if call.Callee == 0 || r.Entities[call.Callee].Kind != EntFn {
		return
	}
	params := r.Fn(call.Callee).TypeParams
	if len(call.Inst) > len(params) {
		return
	}
	own := params[len(params)-len(call.Inst):]
	for i, t := range call.Inst {
		if r.typeParam(own[i]).IsLifetime || !r.Types.WrapsBorrow(t) {
			continue
		}
		d, ok := r.diagAt(f, n, cBorrowPosition, "type arguments: `"+r.Entities[own[i]].Name+"` of `"+r.Entities[call.Callee].Name+"` would be `"+r.TypeString(t)+"`")
		if ok {
			d.Help = []string{"a type parameter never holds a borrow, so `" + r.Entities[own[i]].Name + "` cannot be `" + r.TypeString(t) + "`; take a concrete `Option[&T]`, `Result` or tuple parameter instead of a generic one"}
			r.emitDiag(f, d)
		}
		return
	}
}
