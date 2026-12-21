package build

import (
	"kigumi/internal/compiler/hir"
	midir "kigumi/internal/compiler/mir/ir"
	"kigumi/internal/compiler/sem"
)

// fullState numbers full expressions as they are lowered; each frame's held notes
// whether a temporary of that expression may hold a resource.
type fullState struct {
	next   int32
	frames []fullFrame
	memo   map[sem.TypeID]bool
}

type fullFrame struct {
	id    int32
	held  bool
	depth int
}

func (s *fullState) current() *fullFrame {
	if len(s.frames) == 0 {
		return nil
	}
	return &s.frames[len(s.frames)-1]
}

func (s *fullState) id() int32 {
	if f := s.current(); f != nil {
		return f.id
	}
	return 0
}

func (s *fullState) note(r *sem.Result, t sem.TypeID) {
	f := s.current()
	if f == nil || f.held {
		return
	}
	held, ok := s.memo[t]
	if !ok {
		if s.memo == nil {
			s.memo = map[sem.TypeID]bool{}
		}
		held = r.HoldsResource(t)
		s.memo[t] = held
	}
	f.held = held
}

// fullExpr marks the last instruction of eval, where the plan releases its resource temporaries.
func (b *builder) fullExpr(eval func()) {
	b.full.next++
	b.full.frames = append(b.full.frames, fullFrame{id: b.full.next, depth: len(b.scopes)})
	eval()
	f := b.full.current()
	if f.held {
		b.markFullEnd(f.id)
	}
	b.full.frames = b.full.frames[:len(b.full.frames)-1]
}

// markFullExits closes every active full expression the exit at depth abandons.
func (b *builder) markFullExits(depth int) {
	for i := len(b.full.frames) - 1; i >= 0; i-- {
		f := &b.full.frames[i]
		if f.depth < depth {
			continue
		}
		if f.held {
			b.markExitEnd(f.id)
		}
	}
}

// markExitEnd adds a plan-only marker without adding an instruction to the dump when the block has no instruction to carry it.
func (b *builder) markExitEnd(id int32) {
	blk := b.block()
	if blk.Term.Op != midir.TermNone {
		return
	}
	n := len(blk.Insts)
	switch {
	case n > 0 && blk.Insts[n-1].FullEnd == 0:
		blk.Insts[n-1].FullEnd = id
	default:
		b.emit(midir.Inst{Op: midir.OpNop, FullEnd: id, EndOnly: true})
	}
}

// A block with nothing in it yet holds no temporary the mark could release.
func (b *builder) markFullEnd(id int32) {
	blk := b.block()
	n := len(blk.Insts)
	switch {
	case n == 0 || blk.Term.Op != midir.TermNone:
	case blk.Insts[n-1].FullEnd == 0:
		blk.Insts[n-1].FullEnd = id
	default:
		b.emit(midir.Inst{Op: midir.OpNop, FullEnd: id})
	}
}

func (b *builder) fullValue(eval func() midir.LocalID) midir.LocalID {
	var v midir.LocalID
	b.fullExpr(func() { v = eval() })
	return v
}

// armBody: a braced body already ends its own full expressions.
func (b *builder) armBody(e *hir.Expr) midir.LocalID {
	if e.Kind == hir.BlockExpr {
		return b.exprMoved(e)
	}
	return b.fullValue(func() midir.LocalID { return b.exprMoved(e) })
}

// missValue moves a move-only operand out like an arm's value; a Copy one is read
// in place rather than through exprMoved's extra temporary.
func (b *builder) missValue(e *hir.Expr) midir.LocalID {
	if b.r.IsCopy(e.Type) {
		return b.expr(e)
	}
	return b.exprMoved(e)
}
