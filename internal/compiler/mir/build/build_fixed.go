package build

import (
	"math/big"

	"kigumi/internal/compiler/hir"
	midir "kigumi/internal/compiler/mir/ir"
	opdef "kigumi/internal/compiler/mir/ops"
	"kigumi/internal/compiler/sem"
)

func (b *builder) fixedInline(e *hir.Expr) (midir.LocalID, bool) {
	if e.Async || e.Witness != 0 || b.r.Entity(e.Ent).Kind != sem.EntFn || b.r.Entity(e.Ent).Flags&sem.EfStd == 0 {
		return 0, false
	}
	switch opdef.StdKey(b.r, e.Ent, true) {
	case "prelude.FixedArray.len":
		return b.fixedLen(e)
	case "prelude.FixedArray.get":
		return b.fixedGet(e)
	case "prelude.FixedArray.at":
		return b.fixedAt(e)
	case "prelude.FixedArray.set":
		return b.fixedSet(e)
	case "prelude.FixedArray.withMut":
		return b.fixedWithMut(e)
	case "prelude.FixedArray.filled":
		if !b.r.FixedInline(e.Ent, e.Type) {
			return b.fixedBoxedFill(e), true
		}
		return b.fixedFill(e, false)
	case "array.filled":
		return b.fixedFill(e, false)
	case "array.zeroed":
		return b.fixedFill(e, true)
	case "prelude.FixedArray.of":
		return b.fixedOf(e)
	}
	return 0, false
}

func (b *builder) usize(v int64, e *hir.Expr) midir.LocalID {
	return b.emit(midir.Inst{Op: midir.OpConst, Dst: b.temp(sem.TyUsize), Lit: sem.Literal{Kind: sem.LitInt, Int: big.NewInt(v)}, Type: sem.TyUsize, Node: e.Node})
}

func (b *builder) fixedLen(e *hir.Expr) (midir.LocalID, bool) {
	if len(e.Args[0].Coerce) > 0 || !b.r.FixedInline(e.Ent, e.Args[0].Type) {
		return 0, false
	}
	_, n, _ := b.r.FixedElem(e.Args[0].Type)
	b.expr(e.Args[0])
	return b.usize(n, e), true
}

// A zero fill names the element's zero only for a number, the one T a Zero witness is known for here.
func (b *builder) fixedFill(e *hir.Expr, zero bool) (midir.LocalID, bool) {
	if !b.r.FixedInline(e.Ent, e.Type) {
		return 0, false
	}
	elem, n, _ := b.r.FixedElem(e.Type)
	var v midir.LocalID
	switch {
	case !zero:
		v = b.args(e, e.Args, e.EvalOrder, true, true, e.Ent)[0]
	case b.r.Types.IsInteger(elem):
		v = b.emit(midir.Inst{Op: midir.OpConst, Dst: b.temp(elem), Lit: sem.Literal{Kind: sem.LitInt, Int: big.NewInt(0)}, Type: elem, Node: e.Node})
	case b.r.Types.IsFloat(elem):
		v = b.emit(midir.Inst{Op: midir.OpConst, Dst: b.temp(elem), Lit: sem.Literal{Kind: sem.LitFloat, Float: big.NewFloat(0)}, Type: elem, Node: e.Node})
	default:
		return 0, false
	}
	return b.emit(midir.Inst{Op: midir.OpBuiltin, Dst: b.temp(e.Type), Str: "fixed.fill", Args: []midir.LocalID{v, b.usize(n, e)}, Node: e.Node}), true
}

func (b *builder) fixedBoxedFill(e *hir.Expr) midir.LocalID {
	args := append(b.args(e, e.Args, e.EvalOrder, true, true, e.Ent), b.constArgs(e.ConstArgs, e.Node)...)
	return b.emit(midir.Inst{Op: midir.OpBuiltin, Dst: b.temp(e.Type), Str: "fixed.fill", Args: args, Node: e.Node})
}

func (b *builder) fixedOf(e *hir.Expr) (midir.LocalID, bool) {
	items := b.evalArgs(0, len(e.Args), e.EvalOrder, func(i int) midir.LocalID { return b.argValue(e.Args[i], i, e.Ent, true, true) })
	if !b.r.FixedInline(e.Ent, e.Type) || len(e.Args) == 0 {
		return b.emit(midir.Inst{Op: midir.OpArray, Dst: b.temp(e.Type), Args: items, Node: e.Node}), true
	}
	fa := b.emit(midir.Inst{Op: midir.OpBuiltin, Dst: b.temp(e.Type), Str: "fixed.fill", Args: []midir.LocalID{items[0], b.usize(int64(len(items)), e)}, Node: e.Node})
	for i, v := range items[1:] {
		b.emit(midir.Inst{Op: midir.OpSetIndex, Args: []midir.LocalID{fa, b.usize(int64(i+1), e), v}, Node: e.Node, NoTrap: true})
	}
	return fa, true
}

// A `mut self` receiver must be a plain local, which the ops write in place.
func (b *builder) fixedArgs(e *hir.Expr, mut bool) ([]midir.LocalID, bool) {
	recv := e.Args[0]
	if len(recv.Coerce) > 0 || !b.r.DirectFixed(recv.Type) {
		return nil, false
	}
	var fa midir.LocalID
	if mut {
		if recv.Kind != hir.Local {
			return nil, false
		}
		fa = b.local(recv.Ent)
		if l := b.fn.Locals[fa]; l.Cell || l.Borrowed {
			return nil, false
		}
	}
	return evalOrder(len(e.Args), e.EvalOrder, func(i int) midir.LocalID {
		if i == 0 {
			if mut {
				return fa
			}
			return b.expr(recv)
		}
		return b.argValue(e.Args[i], i-1, e.Ent, true, true)
	}), true
}
