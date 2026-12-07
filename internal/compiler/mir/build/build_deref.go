package build

import (
	"kigumi/internal/compiler/hir"
	midir "kigumi/internal/compiler/mir/ir"
	"kigumi/internal/compiler/sem"
	"kigumi/internal/compiler/syntax"
)

// derefRead copies the referent out of a borrow, whose later writes the copy must not see.
func (b *builder) derefRead(e *hir.Expr) midir.LocalID {
	v := b.referent(e.Args[0], e.Type, e.Node)
	if b.r.Types.Kind(e.Type) == sem.KRef {
		return v
	}
	return b.emit(midir.Inst{Op: midir.OpShare, Dst: b.temp(e.Type), Args: []midir.LocalID{v}, Copy: true, Node: e.Node})
}

// derefBorrow lowers `&*r` for `r: &T` to r itself, which the borrow checker already follows to what r borrows.
func (b *builder) derefBorrow(e *hir.Expr, n syntax.NodeID, t sem.TypeID) (midir.LocalID, bool) {
	src := e.Args[0]
	tt := b.r.Types
	if e.Mut || tt.Kind(src.Type) != sem.KRef || tt.RefMut(src.Type) || tt.Kind(t) != sem.KRef || tt.Node(t).Elem != tt.Node(src.Type).Elem {
		return 0, false
	}
	return b.retagTo(b.expr(src), src.Type, t, n), true
}

// referent reads the value a borrow refers to, through the cell a scalar `&mut` or a cell-holding binding is.
func (b *builder) referent(src *hir.Expr, elem sem.TypeID, n syntax.NodeID) midir.LocalID {
	ref := b.expr(src)
	_, scalar := b.r.ScalarRefElem(src.Type)
	if inner := peelNoOp(src); scalar || inner.Kind == hir.Local && b.cellLocal(b.local(inner.Ent)) {
		return b.emit(midir.Inst{Op: midir.OpCellGet, Dst: b.temp(elem), Args: []midir.LocalID{ref}, Node: n})
	}
	return b.retagTo(ref, src.Type, elem, n)
}
