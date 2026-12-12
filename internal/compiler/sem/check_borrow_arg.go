package sem

import (
	"slices"

	"kigumi/internal/compiler/syntax"
)

// written holds the types whose own annotation already reported a misplaced borrow.
type borrowArgState struct {
	memo       map[TypeID]borrowArg
	seen       map[borrowArgKey]bool
	written    map[borrowArgKey]bool
	borrowErrs int
	pending    []writtenArgs
	callback   map[EntityID][]callbackSig
	settled    bool
}

func (s *borrowArgState) noteWritten(fn EntityID, t TypeID, before int) {
	if s.borrowErrs == before {
		return
	}
	if s.written == nil {
		s.written = map[borrowArgKey]bool{}
	}
	s.written[borrowArgKey{fn, t}] = true
}

type borrowArg struct {
	host  EntityID
	param EntityID
	arg   TypeID
}

type borrowArgKey struct {
	fn EntityID
	t  TypeID
}

func (r *Result) checkBorrowArgs(f FileID, fn EntityID, n syntax.NodeID, t TypeID) bool {
	hit := r.borrowArgHost(t)
	if hit.host == 0 {
		return false
	}
	s := &r.borrowArgs
	if s.seen == nil {
		s.seen = map[borrowArgKey]bool{}
	}
	if k := (borrowArgKey{fn, t}); !s.seen[k] && !s.written[k] {
		s.seen[k] = true
		r.errBorrowArg(f, n, cBorrowTypeArg, hit)
	}
	return true
}

func (r *Result) errBorrowArg(f FileID, n syntax.NodeID, code Code, hit borrowArg) {
	r.errAt(f, n, code, r.Entities[hit.param].Name, r.Entities[hit.host].Name, r.TypeString(hit.arg))
}

func (r *Result) borrowArgHost(t TypeID) borrowArg {
	if t == 0 || t == TyPoison {
		return borrowArg{}
	}
	s := &r.borrowArgs
	if hit, ok := s.memo[t]; ok {
		return hit
	}
	if s.memo == nil {
		s.memo = map[TypeID]borrowArg{}
	}
	s.memo[t] = borrowArg{}
	n := r.Types.Node(t)
	var hit borrowArg
	for _, a := range append([]TypeID{n.Elem}, n.Args...) {
		if hit.host != 0 {
			break
		}
		hit = r.borrowArgHost(a)
	}
	if hit.host == 0 && (n.Kind == KNamed || n.Kind == KIface) {
		hit = r.holdingArg(n.Ent, n.Args)
	}
	s.memo[t] = hit
	return hit
}

// Option, Result and tuples take a borrow by design.
func (r *Result) holdingArg(host EntityID, args []TypeID) borrowArg {
	if r.Types.BorrowWrapper(host) || host == r.Types.futureEnt {
		return borrowArg{}
	}
	params := r.typeParamsOf(host)
	for i, a := range args {
		if i < len(params) && r.typeParam(params[i]).IsLifetime || r.Types.hasPoison(a) || !r.HoldsBorrow(a) {
			continue
		}
		if i >= len(params) {
			return borrowArg{host: host, arg: a, param: host}
		}
		return borrowArg{host: host, arg: a, param: params[i]}
	}
	return borrowArg{}
}

func (r *Result) typeParamsOf(host EntityID) []EntityID {
	switch r.Entities[host].Kind {
	case EntType:
		return r.typeDecl(host).Params
	case EntInterface:
		return r.iface(host).Params
	}
	return nil
}

func (tt *TypeTable) hasPoison(t TypeID) bool {
	if t == TyPoison {
		return true
	}
	n := tt.Node(t)
	return n.Elem != 0 && tt.hasPoison(n.Elem) || slices.ContainsFunc(n.Args, tt.hasPoison)
}
