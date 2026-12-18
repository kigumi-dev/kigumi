package module

import "kigumi/internal/compiler/syntax"

func plainStringList(t *syntax.Tree, n syntax.NodeID) ([]string, bool) {
	if t.Kind(n) != syntax.CallExpr {
		return nil, false
	}
	call := t.View(n).AsCall()
	if call.Callee().Kind() != syntax.ArrayCtor || call.Callee().AsArrayCtor().Len().ID() != 0 {
		return nil, false
	}
	values := make([]string, 0, call.Args().Len())
	for arg := range call.Args().IDs() {
		value, ok := plainString(t, arg)
		if !ok {
			return nil, false
		}
		values = append(values, value)
	}
	return values, true
}
