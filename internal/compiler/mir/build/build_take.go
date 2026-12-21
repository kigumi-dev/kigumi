package build

import (
	"kigumi/internal/compiler/hir"
	midir "kigumi/internal/compiler/mir/ir"
	"kigumi/internal/compiler/sem"
	"kigumi/internal/compiler/syntax"
)

// takesScrutinee: the pattern moved a move-only payload out of an owned scrutinee and left only Copy parts,
// so emptying the scrutinee leaves the bindings as the only owners.
func (b *builder) takesScrutinee(p *hir.Pat, v midir.LocalID, allowTemp bool) bool {
	if p == nil || p.Borrow {
		return false
	}
	_, cell := b.scrutineeCell(v)
	if !cell {
		if l := b.fn.Locals[v]; l.Ent != 0 {
			if !b.wholeLocal(v) {
				return false
			}
		} else if !allowTemp {
			return false
		}
	}
	switch {
	// A whole binding copies a cell's read rather than moving it (bindLocal), so the cell is emptied here too.
	case p.Kind == hir.PatBind:
		moves, _ := b.bindMoves(p.Ent)
		if !moves || cell {
			return moves
		}
		// A named whole local already moved into the binding (bindLocal); a temporary only retained it.
		return !b.wholeLocal(v)
	case p.Kind == hir.PatRecord && !p.Variant:
		if !cell && b.wholeLocal(v) {
			return b.recordTaken(p)
		}
		moves, ok := b.patMovesAll(p)
		return ok && moves
	}
	moves, ok := b.patMovesAll(p)
	return ok && moves
}

// recordTaken: every field is bound whole by value and none is Copy, so no field of the record stays readable.
func (b *builder) recordTaken(p *hir.Pat) bool {
	for _, f := range p.Fields {
		if b.r.IsCopy(f.Type) || (f.Sub != nil && f.Sub.Kind != hir.PatBind) {
			return false
		}
	}
	moves, ok := b.patMovesAll(p)
	return ok && moves
}

// patMovesAll: moves when p binds a move-only value, ok when every part is bound by value or dropped as a wildcard.
func (b *builder) patMovesAll(p *hir.Pat) (moves, ok bool) {
	switch p.Kind {
	case hir.PatWild:
		return false, true
	case hir.PatBind:
		return b.bindMoves(p.Ent)
	case hir.PatLit, hir.PatRange, hir.PatNever:
		return false, true
	case hir.PatCtor:
		if p.IsType || p.Ent == 0 || b.r.Entity(p.Ent).Kind != sem.EntVariant || len(p.Subs) != len(b.r.Variant(p.Ent).Payload) {
			return false, false
		}
		ok = true
		for _, s := range p.Subs {
			m, k := b.patMovesAll(s)
			moves, ok = moves || m, ok && k
		}
		return moves, ok
	case hir.PatRecord:
		if len(p.Fields) != b.patFieldCount(p) {
			return false, false
		}
		ok = true
		for _, f := range p.Fields {
			var m, k bool
			if f.Sub != nil {
				m, k = b.patMovesAll(f.Sub)
			} else {
				m, k = b.bindMoves(f.Bind)
			}
			moves, ok = moves || m, ok && k
		}
		return moves, ok
	}
	return false, false
}

func (b *builder) bindMoves(ent sem.EntityID) (moves, ok bool) {
	bt := b.r.Entity(ent).Type
	if b.r.Types.Kind(bt) == sem.KRef {
		return false, false
	}
	return !b.r.IsCopy(bt), true
}

func (b *builder) patFieldCount(p *hir.Pat) int {
	if p.Ent == 0 {
		return -1
	}
	switch b.r.Entity(p.Ent).Kind {
	case sem.EntVariant:
		return len(b.r.Variant(p.Ent).Payload)
	case sem.EntType:
		return len(b.r.TypeDecl(p.Ent).Fields)
	}
	return -1
}

// takeScrutinee sits at the first moving binding, so a borrow conflict reports there only once.
func (b *builder) takeScrutinee(v midir.LocalID, p *hir.Pat, guarded bool) {
	n := b.movingBind(p)
	if c, ok := b.scrutineeCell(v); ok {
		b.emptyCell(c, n, true)
		return
	}
	t := b.emit(midir.Inst{Op: midir.OpMove, Dst: b.temp(b.fn.Locals[v].Type), Args: []midir.LocalID{v}, Node: n, Guarded: guarded, Rest: true})
	b.emit(midir.Inst{Op: midir.OpDrop, Args: []midir.LocalID{t}, Node: n, Rest: true})
}

func (b *builder) movingBind(p *hir.Pat) syntax.NodeID {
	switch p.Kind {
	case hir.PatBind:
		if m, _ := b.patMovesAll(p); m {
			return p.Node
		}
	case hir.PatCtor:
		for _, s := range p.Subs {
			if n := b.movingBind(s); n != 0 {
				return n
			}
		}
	case hir.PatRecord:
		for _, f := range p.Fields {
			if f.Sub != nil {
				if n := b.movingBind(f.Sub); n != 0 {
					return n
				}
			} else if m, _ := b.bindMoves(f.Bind); m {
				return f.Node
			}
		}
	}
	return 0
}

// takesField moves a bound move-only field out of a named record, leaving the rest to drop with the record's scope.
func (b *builder) takesField(p *hir.Pat, f *hir.PatField, v midir.LocalID) bool {
	// A cell's scrutinee is a read that keeps the record alive past the arm, so even a whole pattern moves each field out.
	if _, cell := b.scrutineeCell(v); !cell && (!b.wholeLocal(v) || b.recordTaken(p)) {
		return false
	}
	if b.guardedArm || f.Payload || p.Variant || p.Borrow || b.r.IsCopy(f.Type) {
		return false
	}
	bind := f.Bind
	if f.Sub != nil {
		if f.Sub.Kind != hir.PatBind {
			return false
		}
		bind = f.Sub.Ent
	}
	return b.r.Types.Kind(b.r.Entity(bind).Type) != sem.KRef
}
