package sem

import "kigumi/internal/compiler/syntax"

func (w *leaseWalk) capturedCall(n syntax.NodeID) (string, bool) {
	r, t := w.c.r, w.c.t
	call := w.c.info.Calls[n]
	if call.Plan == nil || call.Callee == 0 {
		return "", false
	}
	args := call.Plan.Eval
	switch {
	case call.Kind == CallVariant, call.Kind == CallDefinedWrap, r.ListOf(call.Callee):
	case r.Entities[call.Callee].Kind == EntFn:
		switch r.intrinsicKey(call.Callee, r.Fn(call.Callee)) {
		case "std/prelude:Option.unwrap", "std/prelude:Option.expect", "std/prelude:Option.unwrapOr",
			"std/prelude:Result.unwrap", "std/prelude:Result.expect":
			var callee syntax.NodeID
			if t.Kind(n) == syntax.CallExpr {
				callee = t.View(n).AsCall().Callee().ID()
			} else {
				callee = t.View(n).AsWsCall().Callee().ID()
			}
			callee = t.Unparen(callee)
			if t.Kind(callee) == syntax.MemberExpr {
				if name, ok := w.capturedValue(t.View(callee).AsMember().Base().ID()); ok {
					return name, true
				}
			}
		default:
			return "", false
		}
	default:
		return "", false
	}
	for _, arg := range args {
		if name, ok := w.capturedValue(arg); ok {
			return name, true
		}
	}
	return "", false
}
