package sem

import "kigumi/internal/compiler/syntax"

// wrappedLifetimeOf is the one lifetime the borrows inside an Option, Result or tuple type node are tagged with.
func (r *Result) wrappedLifetimeOf(f FileID, scope ScopeID, n syntax.NodeID) EntityID {
	t := r.tree(f)
	var parts []syntax.NodeID
	switch t.Kind(n) {
	case syntax.TypeOptional:
		parts = []syntax.NodeID{t.View(n).AsTypeOptional().Inner().ID()}
	case syntax.TypeResult:
		parts = []syntax.NodeID{t.View(n).AsTypeResult().Inner().ID()}
	case syntax.TypeTuple:
		parts = t.List(n).AppendIDs(nil)
	case syntax.TypePath:
		parts = t.View(n).AsTypePath().Args().AppendIDs(nil)
	}
	var lt EntityID
	for _, p := range parts {
		for t.Kind(p) == syntax.Paren {
			p = t.View(p).AsParen().Inner().ID()
		}
		got := r.explicitLifetimeOf(f, scope, p)
		if got == 0 || got == lt {
			continue
		}
		if lt != 0 {
			return 0
		}
		lt = got
	}
	return lt
}
