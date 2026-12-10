package build

import (
	"fmt"

	"kigumi/internal/compiler/hir"
	"kigumi/internal/compiler/mir"
	midir "kigumi/internal/compiler/mir/ir"
	"kigumi/internal/compiler/sem"
)

// comptime lowers a block's body as a function of its own and leaves a
// placeholder in the enclosing body; the driver evaluates the function in
// the VM's sandbox and folds the result in with Program.Fold.
func (b *builder) comptime(e *hir.Expr) midir.LocalID {
	if cf := b.loweredComptime(e); cf != nil {
		cf.Owner, cf.Block = b.fn, b.cur
		return b.emit(midir.Inst{Op: midir.OpBuiltin, Dst: b.temp(e.Type), Str: "comptime", Index: cf.Slot, Node: e.Node})
	}
	inner := e.Args[0]
	ret := inner.Type
	if b.r.Types.Kind(ret) == sem.KUntyped {
		ret = sem.TyI64
		if inner.Type == sem.TyUntypedFloat {
			ret = sem.TyF64
		}
	}
	f := &midir.Func{Name: fmt.Sprintf("%s.comptime%d", b.fn.Name, len(b.p.Comptime)), File: b.fn.File, Ret: ret}
	cb := &builder{p: b.p, r: b.r, fn: f, locals: map[sem.EntityID]midir.LocalID{}, shared: map[midir.LocalID]bool{}, unowned: map[midir.LocalID]bool{}, ret: ret}
	cb.newBlock()
	cb.pushScope()
	// A const generic parameter the block reads arrives as a leading
	// argument, so the block's own function is evaluated with the value its
	// instantiation fixed rather than an unset local.
	var consts []sem.EntityID
	for _, site := range b.r.Comptime {
		if site.File != b.fn.File || site.Node != e.Node {
			continue
		}
		consts = site.Consts
		break
	}
	for _, p := range consts {
		local, ok := b.r.ConstParamLocal(b.fn.Ent, p)
		if !ok {
			continue
		}
		le := b.r.Entity(local)
		id := midir.LocalID(len(f.Locals))
		f.Locals = append(f.Locals, midir.Local{Name: le.Name, Type: le.Type, Ent: local})
		f.Params = append(f.Params, id)
		cb.locals[local] = id
	}
	v := cb.detach(cb.expr(inner))
	cb.exitScope()
	cb.returnValue(v)
	analyzeOwnership(b.p.input, f, &cb.ghostRuns, b.p.noteMoves)
	b.p.checkBorrowsOf(f)
	slot := len(b.p.Comptime)
	dst := b.emit(midir.Inst{Op: midir.OpBuiltin, Dst: b.temp(e.Type), Str: "comptime", Index: slot, Node: e.Node})
	b.p.Comptime = append(b.p.Comptime, &mir.ComptimeFunc{
		Site:   sem.ComptimeSite{File: b.fn.File, Node: e.Node, Fn: b.fn.Ent, Consts: consts},
		Func:   f,
		Owner:  b.fn,
		Block:  b.cur,
		Slot:   slot,
		Type:   e.Type,
		Consts: consts,
	})
	return dst
}

// loweredComptime is the function a body lowered again already lowered this block to; it must not run twice.
func (b *builder) loweredComptime(e *hir.Expr) *mir.ComptimeFunc {
	if !b.p.relowering {
		return nil
	}
	for _, cf := range b.p.Comptime {
		if cf.Site.File == b.fn.File && cf.Site.Node == e.Node && cf.Site.Fn == b.fn.Ent {
			return cf
		}
	}
	return nil
}
