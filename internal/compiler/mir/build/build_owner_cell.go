package build

import (
	"slices"

	"kigumi/internal/compiler/hir"
	midir "kigumi/internal/compiler/mir/ir"
	ownquery "kigumi/internal/compiler/mir/ownership"
	"kigumi/internal/compiler/sem"
	"kigumi/internal/compiler/syntax"
)

// ownedCell is a move-only local kept in a cell this frame holds alone: one it made, or a capture its closure took by move.
func (b *builder) ownedCell(id midir.LocalID) bool {
	return ownquery.TrackedCell(b.p.input, b.fn.Locals[id]) && (!slices.Contains(b.fn.Params, id) || b.takenCaps[id])
}

func (b *builder) takeCapture(id midir.LocalID) {
	if b.takenCaps == nil {
		b.takenCaps = map[midir.LocalID]bool{}
	}
	b.takenCaps[id] = true
}

// emptyCell has a frame cell give up its reference once its value moved out, so the value's destructor runs at the
// move's consumer rather than at the cell's drop.
func (b *builder) emptyCell(id midir.LocalID, n syntax.NodeID, rest bool) {
	held := b.emit(midir.Inst{Op: midir.OpCellTake, Dst: b.temp(b.fn.Locals[id].Type), Args: []midir.LocalID{id}, Node: n, Rest: rest})
	b.emit(midir.Inst{Op: midir.OpDrop, Args: []midir.LocalID{held}, Node: n, Rest: rest})
}

func (b *builder) takeCell(e *hir.Expr) (midir.LocalID, bool) {
	if e.Kind != hir.Local || len(e.Coerce) > 0 {
		return 0, false
	}
	id, ok := b.locals[e.Ent]
	if !ok || !b.ownedCell(id) {
		return 0, false
	}
	v := b.exprRaw(e)
	b.emptyCell(id, e.Node, false)
	return b.transfer(e, v), true
}

// readCell emits a read of a cell local and remembers the cell, so a pattern that moves out of the read can empty it.
func (b *builder) readCell(id midir.LocalID, t sem.TypeID, n syntax.NodeID) midir.LocalID {
	v := b.emit(midir.Inst{Op: midir.OpCellGet, Dst: b.temp(t), Args: []midir.LocalID{id}, Node: n})
	if b.cellReads == nil {
		b.cellReads = map[midir.LocalID]midir.LocalID{}
	}
	b.cellReads[v] = id
	return v
}

// scrutineeCell is the frame cell a scrutinee temporary was read from.
func (b *builder) scrutineeCell(v midir.LocalID) (midir.LocalID, bool) {
	c, ok := b.cellReads[v]
	return c, ok && b.ownedCell(c)
}

// ownerCellBorrow lends the cell of a local a `let` binding writes whole values into, so they land in the local itself.
func (b *builder) ownerCellBorrow(e *hir.Expr, n syntax.NodeID, t sem.TypeID) (midir.LocalID, bool) {
	base := e.Args[0]
	if !e.Mut || base.Kind != hir.Local || len(base.Coerce) > 0 || !b.r.RefCellOwner(base.Ent) {
		return 0, false
	}
	id := b.local(base.Ent)
	if !b.fn.Locals[id].Cell {
		return 0, false
	}
	return b.emit(midir.Inst{Op: midir.OpBorrow, Dst: b.temp(t), Args: []midir.LocalID{id}, Index: 1, Node: n}), true
}
