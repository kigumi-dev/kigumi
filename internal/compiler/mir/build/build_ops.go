package build

import (
	"kigumi/internal/compiler/hir"
	midir "kigumi/internal/compiler/mir/ir"
	"kigumi/internal/compiler/sem"
	"kigumi/internal/compiler/syntax"
)

// shortAnd gives the false exit its own constant, so what the right operand binds stays tied to a true result.
func (b *builder) shortAnd(e *hir.Expr) midir.LocalID {
	result := b.temp(sem.TyBool)
	l := b.expr(e.Args[0])
	right, no, join := b.newBlockAt(), b.newBlockAt(), b.newBlockAt()
	b.term(midir.Term{Op: midir.TermBranch, Args: []midir.LocalID{l}, Targets: []midir.BlockID{right, no}})
	b.cur = no
	b.assign(result, b.emit(midir.Inst{Op: midir.OpConst, Dst: b.temp(sem.TyBool), Lit: sem.Literal{Kind: sem.LitBool}, Type: sem.TyBool, Node: e.Node}))
	b.jump(join)
	b.cur = right
	b.shortRHS++
	b.pushScope()
	b.assign(result, b.expr(e.Args[1]))
	b.closeOperandScope()
	b.shortRHS--
	b.jump(join)
	b.cur = join
	return result
}

// closeOperandScope ends the scope of an operand that may not run: its temporaries are dropped on this path,
// and its bindings move to the enclosing scope, whose drop of a never-assigned binding is a no-op.
func (b *builder) closeOperandScope() {
	s := b.scopes[len(b.scopes)-1]
	b.scopes = b.scopes[:len(b.scopes)-1]
	outer := b.scopes[len(b.scopes)-1]
	temps := &scope{}
	for _, l := range s.owned {
		if b.fn.Locals[l].Ent == 0 {
			temps.owned = append(temps.owned, l)
		} else {
			outer.owned = append(outer.owned, l)
		}
	}
	b.dropOwnedFrom(temps, 0, nil)
}

// fallback lowers `a || b`: Bool, Option and Result are split inline,
// other types through their `branch` witness.
func (b *builder) fallback(e *hir.Expr) midir.LocalID {
	n := e.Node
	var l midir.LocalID
	lt := e.Args[0].Type
	if e.Ent != 0 {
		ret := b.r.Types.Subst(b.r.Types.Node(b.r.Fn(e.Ent).Sig).Elem, b.r.InstanceSubst(e.Ent, b.r.Types.Node(lt).Args))
		// The witness takes `move self`, so a named left operand moves into the call like any receiver.
		args := []midir.LocalID{b.exprMoved(e.Args[0])}
		args = append(args, b.ctxArgs(e)...)
		l = b.emit(midir.Inst{Op: midir.OpCall, Dst: b.temp(ret), Ent: e.Ent, Args: args, Node: n})
		lt = ret
	} else {
		l = b.expr(e.Args[0])
	}
	result := b.temp(e.Type)
	// The Option / Result temporary is owned by a scope that opens after
	// it is assigned and closes at the join, so both arms release it.
	if lt != sem.TyBool {
		b.pushScope()
		b.ownTemp(l)
	}
	hitBlock, missBlock, join := b.newBlockAt(), b.newBlockAt(), b.newBlockAt()
	var hit, miss midir.LocalID
	var isHit midir.LocalID
	ltn := b.r.Types.Node(lt)
	switch {
	case lt == sem.TyBool:
		isHit = l
	case ltn.Kind == sem.KNamed:
		hitName := "Some"
		if ltn.Ent == b.r.Types.ResultEnt() {
			hitName = "Ok"
		} else if ltn.Ent == b.r.LangItem("Branch") {
			hitName = "Hit"
		}
		isHit = b.emit(midir.Inst{Op: midir.OpIsVariant, Dst: b.temp(sem.TyBool), Ent: b.variantNamed(ltn.Ent, hitName), Args: []midir.LocalID{l}, Node: n})
	}
	b.term(midir.Term{Op: midir.TermBranch, Args: []midir.LocalID{isHit}, Targets: []midir.BlockID{hitBlock, missBlock}})
	b.cur = hitBlock
	if lt == sem.TyBool {
		hit = l
	} else {
		hit = b.emit(midir.Inst{Op: midir.OpPayload, Dst: b.temp(ltn.Args[0]), Args: []midir.LocalID{l}, Node: n, Place: true})
	}
	switch {
	case e.HitLift:
		// The lifting constructor takes the payload place itself; a guard mark before it would read as a second take.
		hit = b.coerce(e.Coercion, n, hit)
	case lt != sem.TyBool && !b.r.IsCopy(ltn.Args[0]):
		b.emit(midir.Inst{Op: midir.OpNop, Args: []midir.LocalID{hit}, Node: n, Guarded: true})
	}
	b.assign(result, hit)
	b.jump(join)
	b.cur = missBlock
	if ltn.Kind == sem.KNamed && len(ltn.Args) > 1 {
		miss = b.emit(midir.Inst{Op: midir.OpPayload, Dst: b.temp(ltn.Args[1]), Args: []midir.LocalID{l}, Node: n})
	} else {
		miss = b.unit(n)
	}
	// The miss binding lives in the miss arm only: dropping it at the join
	// would read it on the hit path, which never assigned it.
	b.pushScope()
	if e.Param != nil {
		pl := b.declare(e.Param.Ent)
		b.assign(pl, miss)
	}
	b.assign(result, b.fullValue(func() midir.LocalID { return b.missValue(e.Args[1]) }))
	b.exitScope()
	b.jump(join)
	b.cur = join
	if lt != sem.TyBool {
		b.exitScope()
	}
	return result
}

// pipe lowers `a |> (v) => body`: the lambda applied to a. Calls on the
// right of `|>` take the left operand as an ordinary first argument and
// never reach here.
func (b *builder) pipe(e *hir.Expr) midir.LocalID {
	a := b.exprMoved(e.Args[0])
	fn := b.expr(e.Args[1])
	return b.emit(midir.Inst{Op: midir.OpCallValue, Dst: b.temp(e.Type), Args: []midir.LocalID{fn, a}, Node: e.Node})
}

func (b *builder) try(e *hir.Expr) midir.LocalID {
	n := e.Node
	v := b.expr(e.Args[0])
	rt := e.Args[0].Type
	if b.r.Types.Kind(rt) == sem.KRef {
		rt = b.r.Types.Node(rt).Elem
	}
	val, errT, _ := b.r.Types.IsResult(rt)
	ok := b.emit(midir.Inst{Op: midir.OpIsVariant, Dst: b.temp(sem.TyBool), Ent: b.variantNamed(b.r.Types.ResultEnt(), "Ok"), Args: []midir.LocalID{v}, Node: n})
	yes, no := b.newBlockAt(), b.newBlockAt()
	b.term(midir.Term{Op: midir.TermBranch, Args: []midir.LocalID{ok}, Targets: []midir.BlockID{yes, no}})
	b.cur = no
	if b.forwardErr(e, v, rt) {
		b.cur = yes
		p := b.emit(midir.Inst{Op: midir.OpPayload, Dst: b.temp(val), Args: []midir.LocalID{v}, Node: n, Place: true})
		b.dropUnwrapped(v, n)
		return p
	}
	err := b.emit(midir.Inst{Op: midir.OpPayload, Dst: b.temp(errT), Args: []midir.LocalID{v}, Node: n})
	if e.BoxType != 0 {
		err = b.emit(midir.Inst{Op: midir.OpBox, Dst: b.temp(b.r.Types.Iface(b.r.Types.ErrorEnt(), nil)), Type: e.BoxType, Args: []midir.LocalID{err}, Node: n})
	}
	b.dropUnwrapped(v, n)
	b.failWith(n, err)
	b.cur = yes
	p := b.emit(midir.Inst{Op: midir.OpPayload, Dst: b.temp(val), Args: []midir.LocalID{v}, Node: n, Place: true})
	b.dropUnwrapped(v, n)
	return p
}

// forwardErr returns the Result a `?` took apart instead of rebuilding Err,
// which allocates; it needs one Result type and an owned temporary that carries no borrow into the return.
func (b *builder) forwardErr(e *hir.Expr, v midir.LocalID, rt sem.TypeID) bool {
	ret := b.ret
	if ret == 0 {
		ret = b.fn.Ret
	}
	if e.BoxType != 0 || ret == 0 || ret != rt || b.fn.Locals[v].Ent != 0 || b.r.Types.CarriesBorrow(rt) {
		return false
	}
	if b.r.Types.Kind(e.Args[0].Type) == sem.KRef {
		return false
	}
	b.closeTaskScope(e.Node)
	b.unwindTo(0, true)
	b.returnValue(v)
	return true
}

// dropUnwrapped releases the Result a `?` took apart. Extracting the payload
// gives it its own reference, and the Result temporary is read from both the
// Ok and the Err block, which is exactly the shape the back end refuses to
// release on its own.
func (b *builder) dropUnwrapped(v midir.LocalID, n syntax.NodeID) {
	if b.fn.Locals[v].Ent == 0 {
		b.emit(midir.Inst{Op: midir.OpDrop, Args: []midir.LocalID{v}, Node: n})
	}
}
