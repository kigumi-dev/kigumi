package sem

import "kigumi/internal/compiler/syntax"

// wrappedArgState memoizes wrappedArgHost per type and reports each offending type once per function; written
// holds the types a function's own annotations already got E220 for.
type wrappedArgState struct {
	memo       map[TypeID]wrappedArg
	seen       map[wrappedArgKey]bool
	written    map[wrappedArgKey]bool
	borrowErrs int
}

// noteWritten records t, resolved from an annotation in fn, when resolving it reported a misplaced borrow.
func (s *wrappedArgState) noteWritten(fn EntityID, t TypeID, before int) {
	if s.borrowErrs == before {
		return
	}
	if s.written == nil {
		s.written = map[wrappedArgKey]bool{}
	}
	s.written[wrappedArgKey{fn, t}] = true
}

type wrappedArg struct {
	host EntityID
	arg  TypeID
}

type wrappedArgKey struct {
	fn EntityID
	t  TypeID
}

// checkWrappedArgs rejects an inferred type that hands an Option, Result or tuple carrying a borrow to any other
// generic type: a record, a variant payload or a container would keep the borrow as a field does.
func (r *Result) checkWrappedArgs(f FileID, fn EntityID, n syntax.NodeID, t TypeID) bool {
	hit := r.wrappedArgHost(t)
	if hit.host == 0 {
		return false
	}
	s := &r.wrappedArgs
	if s.seen == nil {
		s.seen = map[wrappedArgKey]bool{}
	}
	if k := (wrappedArgKey{fn, t}); !s.seen[k] && !s.written[k] {
		s.seen[k] = true
		if d, ok := r.diagAt(f, n, cLifetimeEscapes, r.TypeString(hit.arg), "`"+r.Entities[hit.host].Name+"`"); ok {
			d.Help = []string{"`" + r.Entities[hit.host].Name + "` keeps its contents after the borrow's owner may be gone; keep the value in a local or a parameter, or store an owned copy of the referent"}
			r.emitDiag(f, d)
		}
	}
	return true
}

// A Future is left to the await check, which already follows the borrows a pending call holds.
func (r *Result) wrappedArgHost(t TypeID) wrappedArg {
	if t == 0 || t == TyPoison {
		return wrappedArg{}
	}
	s := &r.wrappedArgs
	if hit, ok := s.memo[t]; ok {
		return hit
	}
	if s.memo == nil {
		s.memo = map[TypeID]wrappedArg{}
	}
	s.memo[t] = wrappedArg{}
	n := r.Types.Node(t)
	var hit wrappedArg
	if (n.Kind == KNamed || n.Kind == KIface) && !r.Types.BorrowWrapper(n.Ent) && n.Ent != r.Types.futureEnt {
		for _, a := range n.Args {
			if r.Types.WrapsBorrow(a) {
				hit = wrappedArg{host: n.Ent, arg: a}
				break
			}
		}
	}
	for _, a := range append([]TypeID{n.Elem}, n.Args...) {
		if hit.host != 0 {
			break
		}
		hit = r.wrappedArgHost(a)
	}
	s.memo[t] = hit
	return hit
}
