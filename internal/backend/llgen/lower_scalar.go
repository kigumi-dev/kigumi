package llgen

import (
	"fmt"
	"strings"

	midir "kigumi/internal/compiler/mir/ir"
	"kigumi/internal/compiler/sem"
)

// tryScalarInst emits in on native registers when e.scalar allows it with
// no box, reporting whether it fully handled in (else the caller boxes).
func (e *emitter) tryScalarInst(sb *strings.Builder, f *midir.Func, in midir.Inst) bool {
	switch in.Op {
	case midir.OpConst:
		return e.scalarConst(sb, in)
	case midir.OpBinary:
		return e.scalarBinary(sb, f, in)
	case midir.OpUnary:
		if in.Str == "cast" {
			return false
		}
		return e.scalarUnary(sb, f, in)
	case midir.OpAlias, midir.OpShare, midir.OpMove, midir.OpCopy:
		return e.scalarCopyLike(sb, f, in)
	case midir.OpCall:
		if e.volatileReadCall(in) && e.isScalar(in.Dst) {
			e.volatileReadNative(sb, f, in)
			return true
		}
		if op := e.wideCallOp(f, in); op != "" {
			return e.wideCall(sb, f, in, op)
		}
		if e.rawConvert(f, in) {
			return e.rawConvertInst(sb, f, in)
		}
		return e.tryCNativeCall(sb, f, in)
	case midir.OpGlobalGet, midir.OpGlobalSet:
		return e.tryDirectStaticInst(sb, f, in)
	case midir.OpBuiltin:
		return e.tryAtomicInst(sb, f, in) || e.tryVolatileAt(sb, f, in)
	case midir.OpDrop, midir.OpRelease:
		// A value this pass never boxed has no refcount to manage.
		return e.isScalar(in.Args[0])
	}
	return false
}

func (e *emitter) isScalar(l midir.LocalID) bool {
	_, ok := e.scalar[l]
	return ok
}

func (e *emitter) loadNative(sb *strings.Builder, l midir.LocalID) Value {
	info := e.scalar[l]
	t := e.newTmp()
	fmt.Fprintf(sb, "  %s = load %s, ptr %%l%d\n", t, info.Ty, l)
	return Value{Type: info.Ty, Text: t}
}

func (e *emitter) storeNative(sb *strings.Builder, l midir.LocalID, v Value) {
	fmt.Fprintf(sb, "  store %s %s, ptr %%l%d\n", v.Type, v.Text, l)
}

// boxNative is the only place this pass ever allocates, at the boundaries
// the plan calls for (a call argument, a store, a return, ...).
func (e *emitter) boxNative(sb *strings.Builder, info scalarInfo, v Value) string {
	switch info.Ty {
	case TI64:
		return e.irb(sb).Call(rtInt, v, vi32(info.Nk)).Text
	case TI128:
		lo, hi := e.splitWide(sb, v.Text)
		return e.irb(sb).Call(rtBoxInt128, lo, hi, vi32(info.Nk)).Text
	case TDouble:
		return e.irb(sb).Call(rtFloat, v, vi32(info.Nk)).Text
	case TFloat:
		return e.irb(sb).Call(rtFloat, vdouble(e.extendFloat(sb, v.Text)), vi32(info.Nk)).Text
	case TI1:
		return e.boolBox(sb, v.Text)
	case TI32:
		return e.irb(sb).Call(rtChar, v).Text
	case TCPtr:
		return e.irb(sb).Call(rtPtr, vptr(v.Text)).Text
	}
	panic("llgen: boxNative: unknown scalar type")
}

// boolBox widens to the `int` rt_bool is written as: an i1 argument leaves
// the rest of the register undefined, which an aggregate read exposes.
func (e *emitter) boolBox(sb *strings.Builder, bit string) string {
	t := e.newTmp()
	fmt.Fprintf(sb, "  %s = zext i1 %s to i32\n", t, bit)
	return e.irb(sb).Call(rtBool, vi32text(t)).Text
}

// unboxScalar is a borrow, like the plain (non-scalar) e.load it stands in
// for: it never retains.
func (e *emitter) unboxScalar(sb *strings.Builder, ty Type, ptrVal string) Value {
	switch ty {
	case TI64:
		return Value{Type: TI64, Text: e.irb(sb).Call(rtIntVal, vptr(ptrVal)).Text}
	case TI128:
		return e.joinWide(sb, Value{Type: TI64, Text: e.irb(sb).Call(rtInt128Lo, vptr(ptrVal)).Text}, Value{Type: TI64, Text: e.irb(sb).Call(rtInt128Hi, vptr(ptrVal)).Text})
	case TDouble:
		return Value{Type: TDouble, Text: e.irb(sb).Call(rtFloatVal, vptr(ptrVal)).Text}
	case TFloat:
		return Value{Type: TFloat, Text: e.narrowFloat(sb, e.irb(sb).Call(rtFloatVal, vptr(ptrVal)).Text)}
	case TI1:
		return Value{Type: TI1, Text: e.irb(sb).Call(rtTruth, vptr(ptrVal)).Text}
	case TI32:
		return Value{Type: TI32, Text: e.irb(sb).Call(rtCharVal, vptr(ptrVal)).Text}
	case TCPtr:
		return Value{Type: TCPtr, Text: e.irb(sb).Call(rtPtrVal, vptr(ptrVal)).Text}
	}
	panic("llgen: unbox: unknown scalar type")
}

// scalarOperand unboxes l's current box when l isn't itself native (never
// a disqualifying use — see classifyArgs).
func (e *emitter) scalarOperand(sb *strings.Builder, f *midir.Func, l midir.LocalID) (Value, bool) {
	if _, ok := e.scalar[l]; ok {
		return e.loadNative(sb, l), true
	}
	ty, ok := e.scalarType(e.operandType(f.Locals[l].Type))
	if !ok {
		return Value{}, false
	}
	return e.unboxScalar(sb, ty, e.load(sb, l)), true
}

// operandType reads a reference to a scalar as the scalar: the unbox helpers follow it to the box.
func (e *emitter) operandType(t sem.TypeID) sem.TypeID {
	if e.r.Types.Kind(t) == sem.KRef {
		return e.r.Types.Node(t).Elem
	}
	return t
}

// storeMaybeScalar is the fallback half of classifyDst's contract: dst can
// be classified native even when tryScalarInst declined it (e.g. a `&T`
// operand pre-monomorphization), so the boxed result is unboxed here instead.
func (e *emitter) storeMaybeScalar(sb *strings.Builder, dst midir.LocalID, res string) {
	if info, ok := e.scalar[dst]; ok {
		v := e.unboxScalar(sb, info.Ty, res)
		e.releaseScalarBox(sb, info.Ty, res)
		e.storeNative(sb, dst, v)
		return
	}
	e.store(sb, dst, res)
}

// storeScalarResult boxes v on the way in if dst wasn't itself classified
// native (some other use of dst disqualified it).
func (e *emitter) storeScalarResult(sb *strings.Builder, f *midir.Func, dst midir.LocalID, v Value) {
	if _, ok := e.scalar[dst]; ok {
		e.storeNative(sb, dst, v)
		return
	}
	e.store(sb, dst, e.boxNative(sb, scalarInfo{Ty: v.Type, Nk: e.numKind(f.Locals[dst].Type)}, v))
}

// scalarBoxOnDemand's caller must release the box right after use; nothing
// else ever will (releasing an immortal literal is a no-op).
func (e *emitter) scalarBoxOnDemand(sb *strings.Builder, l midir.LocalID) string {
	if slot, ok := e.litSlot(l); ok {
		return slot
	}
	info := e.scalar[l]
	return e.boxNative(sb, info, e.loadNative(sb, l))
}

// litSlot names the immortal a local holding a literal was given, so the
// boundaries this pass boxes at read it instead of allocating.
func (e *emitter) litSlot(l midir.LocalID) (string, bool) {
	key, ok := e.constKey[l]
	if !ok || e.constVals[key].lit == nil {
		return "", false
	}
	return e.constSlotName(key), true
}

// releaseScalarArgs releases the ephemeral boxes classifyArgs allows for a
// scalar-classified argument; nothing else will ever release these.
func (e *emitter) releaseScalarArgs(sb *strings.Builder, in midir.Inst, args []string) {
	for i, a := range in.Args {
		if e.isScalar(a) && args[i] != "" {
			e.releaseScalarBox(sb, e.scalar[a].Ty, args[i])
		}
	}
}

// releaseScalarBox skips a Bool box: rt_bool hands out two immortals.
func (e *emitter) releaseScalarBox(sb *strings.Builder, ty Type, box string) {
	if ty != TI1 {
		e.irb(sb).Call(rtRelease, vptr(box))
	}
}
