package build

import "kigumi/internal/compiler/hir"

// A store whose right-hand side writes the root of its place takes the place's base projections after it: the write may
// replace the element or field they would have pointed into.
func (b *builder) lateBase(s *hir.Stmt) bool {
	pl := s.Place
	if pl.Kind != hir.PlaceField && pl.Kind != hir.PlaceIndex || s.Expr == nil {
		return false
	}
	root := pathRoot(pl.Base)
	if root == 0 || !b.stableChain(pl.Base, s.Expr) {
		return false
	}
	_, lends := b.r.MutRefElem(b.r.Entity(root).Type)
	id, ok := b.locals[root]
	return b.writtenLater(localWrites{r: b.r, ent: root, moves: lends, lends: lends, calls: ok && b.fn.Locals[id].Cell}, []*hir.Expr{s.Expr})
}

// stableChain: reading the projections again after the right-hand side takes the same path.
func (b *builder) stableChain(e, rhs *hir.Expr) bool {
	for e != nil {
		switch e.Kind {
		case hir.Local:
			return true
		case hir.Index:
			if !b.stableIndex(e.Args[1], rhs) {
				return false
			}
			e = e.Args[0]
		case hir.Field, hir.Wrap, hir.DefinedWrap, hir.DefinedUnwrap:
			e = e.Args[0]
		default:
			return false
		}
	}
	return false
}

func (b *builder) stableIndex(x, rhs *hir.Expr) bool {
	switch x.Kind {
	case hir.Lit:
		return true
	case hir.Local:
		return !b.writtenLater(localWrites{r: b.r, ent: x.Ent}, []*hir.Expr{rhs})
	}
	return false
}

func (b *builder) rebased(p place, late bool) place {
	if late {
		p.base = b.storeBase(p.src.Base)
	}
	return p
}
