package verify

import (
	"kigumi/internal/compiler/mir"
	midir "kigumi/internal/compiler/mir/ir"
)

func (p *verifier) byAddress(in midir.Inst, k int) bool {
	if in.Op != midir.OpCall {
		return false
	}
	g := p.ByEnt[in.Ent]
	return g != nil && g.DSig.Ref(k) != midir.ByValue
}

func (p *verifier) verifyAddr(f *midir.Func) *Error {
	if len(f.Addr) == 0 {
		return p.verifyRefParams(f)
	}
	defs := make([]int, len(f.Locals))
	for _, prm := range f.Params {
		defs[prm]++
	}
	for bid, blk := range f.Blocks {
		for i, in := range blk.Insts {
			if in.Op.Yields() {
				defs[in.Dst]++
				if f.IsAddr(in.Dst) {
					if err := p.addrDef(f, midir.BlockID(bid), i, in); err != nil {
						return err
					}
				}
			}
			for k, a := range in.Args {
				if f.IsAddr(a) && !p.addrUse(f, in, k) {
					return fail("addr", midir.BlockID(bid), i, "%s reads %s, which is held by address, in a way that needs a box", in.Op, p.LocalName(f, a))
				}
			}
		}
		for _, a := range blk.Term.Args {
			if f.IsAddr(a) {
				return fail("addr", midir.BlockID(bid), len(blk.Insts), "terminator reads %s, which is held by address", p.LocalName(f, a))
			}
		}
	}
	for l := range f.Locals {
		if f.IsAddr(midir.LocalID(l)) && (!f.IsDirect(midir.LocalID(l)) || defs[l] != 1 || f.Async) {
			return &Error{Rule: "addr", Msg: p.LocalName(f, midir.LocalID(l)) + " is held by address but is not a direct local defined once"}
		}
	}
	return p.verifyRefParams(f)
}

func (p *verifier) verifyRefParams(f *midir.Func) *Error {
	if f.DSig == nil {
		return nil
	}
	for i, prm := range f.Params {
		if (f.DSig.Ref(i) != midir.ByValue) != f.IsAddr(prm) {
			return &Error{Rule: "addr", Msg: "parameter " + p.LocalName(f, prm) + " is taken by address only if the signature says so"}
		}
	}
	return nil
}

func (p *verifier) addrDef(f *midir.Func, bid midir.BlockID, i int, in midir.Inst) *Error {
	src := in.Args
	switch in.Op {
	case midir.OpBorrow, midir.OpNewCell, midir.OpCellGet, midir.OpAlias, midir.OpMove, midir.OpField, midir.OpFieldMove, midir.OpIndex:
	case midir.OpShare:
		if in.Copy {
			return fail("addr", bid, i, "a copy cannot be held by address")
		}
	case midir.OpBuiltin:
		if in.Str != "iter.at" && in.Str != "iter.at_ref" {
			return fail("addr", bid, i, "builtin %s defines %s, which is held by address", in.Str, p.LocalName(f, in.Dst))
		}
	default:
		return fail("addr", bid, i, "%s defines %s, which is held by address", in.Op, p.LocalName(f, in.Dst))
	}
	if len(src) == 0 || !f.IsDirect(src[0]) {
		return fail("addr", bid, i, "%s names the storage of %s, which is boxed", in.Op, p.LocalName(f, in.Dst))
	}
	return nil
}

func (p *verifier) addrUse(f *midir.Func, in midir.Inst, k int) bool {
	switch in.Op {
	case midir.OpField, midir.OpFieldMove, midir.OpIndex, midir.OpDrop, midir.OpRelease, midir.OpCellSet, midir.OpCellTake, midir.OpSetField, midir.OpSetIndex,
		midir.OpAlias, midir.OpMove, midir.OpBorrow, midir.OpNewCell, midir.OpCellGet, midir.OpShare, midir.OpCopy:
		return true
	case midir.OpBuiltin:
		return mir.ProtoBuiltin(in) || mir.IterBuiltin(in)
	case midir.OpCall:
		return p.byAddress(in, k) || p.ByEnt[in.Ent] != nil && p.ByEnt[in.Ent].DSig.Param(k) != 0
	case midir.OpBoxDirect, midir.OpStoreBack:
		return true
	}
	return false
}
