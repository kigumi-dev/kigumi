package build

import (
	"kigumi/internal/compiler/hir"
	midir "kigumi/internal/compiler/mir/ir"
	"kigumi/internal/compiler/sem"
	"kigumi/internal/compiler/syntax"
)

// capture hands a closure one local by the mode sem gave it. A Cell capture, or a non-moving one of a move-only local a
// passed lambda writes, shares the cell; any other capture copies the value at creation, or takes it when it moves.
func (b *builder) capture(cap *hir.LocalDecl, n syntax.NodeID) midir.LocalID {
	id := b.local(cap.Ent)
	loc := b.fn.Locals[id]
	switch {
	case loc.Cell && !cap.Cell && !cap.Move && (b.r.IsCopy(loc.Type) || !sharedCell(b.r, cap.Ent)):
		return b.cellValue(id, n)
	case loc.Cell && cap.Move && !b.r.IsCopy(loc.Type):
		return b.capturedCell(id, n)
	case loc.Cell || cap.Cell && !cap.Move:
		return id
	case cap.Cell:
		return b.closureCell(b.emit(midir.Inst{Op: midir.OpMove, Dst: b.temp(loc.Type), Args: []midir.LocalID{id}, Node: n}), n)
	case cap.Move:
		return b.emit(midir.Inst{Op: midir.OpMove, Dst: b.temp(loc.Type), Args: []midir.LocalID{id}, Node: n})
	}
	return b.emit(midir.Inst{Op: midir.OpCopy, Dst: b.temp(loc.Type), Args: []midir.LocalID{id}, Node: n})
}

// sharedCell is a local a lambda passed to a call writes, whose cell the closures over it share.
func sharedCell(r *sem.Result, ent sem.EntityID) bool {
	return r.Entity(ent).Flags&sem.EfCapturedMut != 0
}

// cellValue hands a closure the value a cell holds now, shared as a plain local's copy would be.
func (b *builder) cellValue(id midir.LocalID, n syntax.NodeID) midir.LocalID {
	t := b.fn.Locals[id].Type
	v := b.emit(midir.Inst{Op: midir.OpCellGet, Dst: b.temp(t), Args: []midir.LocalID{id}, Node: n})
	if b.r.IsCopy(t) {
		return v
	}
	return b.emit(midir.Inst{Op: midir.OpCopy, Dst: b.temp(t), Args: []midir.LocalID{v}, Node: n})
}

// capturedCell moves a cell's value into a cell of the closure's own, as a plain local moves into the closure. A cell
// this frame does not hold alone is not emptied, so the move out of it is left for the move-from-borrow check to reject.
func (b *builder) capturedCell(id midir.LocalID, n syntax.NodeID) midir.LocalID {
	v := b.emit(midir.Inst{Op: midir.OpCellGet, Dst: b.temp(b.fn.Locals[id].Type), Args: []midir.LocalID{id}, Node: n})
	if b.ownedCell(id) {
		b.emptyCell(id, n, false)
	}
	return b.closureCell(b.emit(midir.Inst{Op: midir.OpMove, Dst: b.temp(b.fn.Locals[id].Type), Args: []midir.LocalID{v}, Node: n}), n)
}

func (b *builder) closureCell(v midir.LocalID, n syntax.NodeID) midir.LocalID {
	cell := b.temp(b.fn.Locals[v].Type)
	b.fn.Locals[cell].Cell = true
	return b.emit(midir.Inst{Op: midir.OpNewCell, Dst: cell, Args: []midir.LocalID{v}, Node: n})
}
