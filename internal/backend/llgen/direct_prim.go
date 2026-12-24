package llgen

import (
	"fmt"
	"strings"

	midir "kigumi/internal/compiler/mir/ir"
	opdef "kigumi/internal/compiler/mir/ops"
)

var (
	rtDLen        = RuntimeFn{Name: "rt_d_len", Params: []Type{TPtr}, Ret: TI64}
	rtDArrayLen   = RuntimeFn{Name: "rt_d_array_len", Params: []Type{TPtr}, Ret: TI64}
	rtDBlockLen   = RuntimeFn{Name: "rt_d_block_len", Params: []Type{TPtr}, Ret: TI64}
	rtDArgsLen    = RuntimeFn{Name: "rt_d_args_len", Params: []Type{TPtr}, Ret: TI64}
	rtDMapSeed    = RuntimeFn{Name: "rt_d_map_seed", Params: nil, Ret: TI64}
	rtDBytesGet   = RuntimeFn{Name: "rt_d_bytes_get", Params: []Type{TPtr, TI64, TPtr}, Ret: TI32}
	rtDArrayGet   = RuntimeFn{Name: "rt_d_array_get", Params: []Type{TPtr, TI64, TPtr}, Ret: TI32}
	rtDParseFloat = RuntimeFn{Name: "rt_d_parse_float", Params: []Type{TPtr, TPtr}, Ret: TI32}
	rtDBufGetWord = RuntimeFn{Name: "rt_d_buf_get_word", Params: []Type{TPtr, TI64}, Ret: TI64}
	rtDBufSetWord = RuntimeFn{Name: "rt_d_buf_set_word", Params: []Type{TPtr, TI64, TI64}, Ret: TVoid}
	rtDHashInt    = RuntimeFn{Name: "rt_d_hash_int", Params: []Type{TI64, TI32}, Ret: TI64}
	rtDHashBool   = RuntimeFn{Name: "rt_d_hash_bool", Params: []Type{TI32}, Ret: TI64}
	rtDHashChar   = RuntimeFn{Name: "rt_d_hash_char", Params: []Type{TI32}, Ret: TI64}
	rtDHashFloat  = RuntimeFn{Name: "rt_d_hash_float", Params: []Type{TDouble, TI32}, Ret: TI64}
)

func (e *emitter) directPrimCall(sb *strings.Builder, f *midir.Func, in midir.Inst) {
	if in.DPrim == opdef.DPTryRef || in.DPrim == opdef.DPTryOpt {
		e.tryRefCall(sb, f, in)
		return
	}
	args := make([]Value, len(in.Args))
	for i, l := range in.Args {
		args[i] = e.primArg(sb, f, l)
	}
	if e.scalarPrimCall(sb, f, in, args) {
		return
	}
	b := e.irb(sb)
	switch in.DPrim {
	case opdef.DPBufferGetWord:
		e.storeScalarBits(sb, f, in.Dst, b.Call(rtDBufGetWord, args[0], args[1]).Text)
		return
	case opdef.DPBufferSetWord:
		b.Call(rtDBufSetWord, args[0], args[1], args[2])
		e.store(sb, in.Dst, b.Call(rtUnit).Text)
		return
	case opdef.DPLen:
		e.storeScalarBits(sb, f, in.Dst, b.Call(rtDLen, args[0]).Text)
		return
	case opdef.DPArrayLen:
		e.storeScalarBits(sb, f, in.Dst, b.Call(rtDArrayLen, args[0]).Text)
		return
	case opdef.DPBlockLen:
		e.storeScalarBits(sb, f, in.Dst, b.Call(rtDBlockLen, args[0]).Text)
		return
	case opdef.DPArgsLen:
		e.storeScalarBits(sb, f, in.Dst, b.Call(rtDArgsLen, args[0]).Text)
		return
	case opdef.DPMapSeed:
		e.storeScalarBits(sb, f, in.Dst, b.Call(rtDMapSeed).Text)
		return
	}
	out := e.stackSlot(sb, "i64")
	var present Value
	switch in.DPrim {
	case opdef.DPBytesGet:
		present = b.Call(rtDBytesGet, args[0], args[1], vptr(out))
	case opdef.DPArrayGet:
		present = b.Call(rtDArrayGet, args[0], args[1], vptr(out))
	case opdef.DPArrayFirst:
		present = b.Call(rtDArrayGet, args[0], vi64(0), vptr(out))
	case opdef.DPArrayLast:
		n, last := b.Call(rtDArrayLen, args[0]).Text, e.newTmp()
		fmt.Fprintf(sb, "  %s = sub i64 %s, 1\n", last, n)
		present = b.Call(rtDArrayGet, args[0], vi64text(last), vptr(out))
	case opdef.DPCharFromInt:
		present = e.charFromInt(sb, args[0], out)
	case opdef.DPParseFloat:
		present = b.Call(rtDParseFloat, args[0], vptr(out))
	case opdef.DPConvert:
		present = e.convertRaw(sb, f, in, args[0], out)
	}
	bits := e.newTmp()
	fmt.Fprintf(sb, "  %s = load i64, ptr %s\n", bits, out)
	if _, ok := e.direct[in.Dst]; ok {
		e.storeOptionBits(sb, in.Dst, present.Text, bits)
		return
	}
	e.storeScalarBits(sb, f, in.Dst, bits)
}

// A Bool widens: an i1 argument leaves the rest of a C int undefined.
func (e *emitter) primArg(sb *strings.Builder, f *midir.Func, l midir.LocalID) Value {
	if _, ok := e.scalarType(f.Locals[l].Type); !ok {
		return vptr(e.load(sb, l))
	}
	v, _ := e.scalarOperand(sb, f, l)
	if v.Type == TI1 {
		t := e.newTmp()
		fmt.Fprintf(sb, "  %s = zext i1 %s to i32\n", t, v.Text)
		return vi32text(t)
	}
	return v
}

func (e *emitter) fromBits(sb *strings.Builder, ty Type, bits string) string {
	t := e.newTmp()
	switch ty {
	case TDouble:
		fmt.Fprintf(sb, "  %s = bitcast i64 %s to double\n", t, bits)
	case TFloat:
		d := e.newTmp()
		fmt.Fprintf(sb, "  %s = bitcast i64 %s to double\n  %s = fptrunc double %s to float\n", d, bits, t, d)
	case TI1:
		fmt.Fprintf(sb, "  %s = icmp ne i64 %s, 0\n", t, bits)
	case TI32:
		fmt.Fprintf(sb, "  %s = trunc i64 %s to i32\n", t, bits)
	default:
		return bits
	}
	return t
}

func (e *emitter) storeScalarBits(sb *strings.Builder, f *midir.Func, dst midir.LocalID, bits string) {
	ty, _ := e.scalarType(f.Locals[dst].Type)
	e.storeScalarResult(sb, f, dst, Value{Type: ty, Text: e.fromBits(sb, ty, bits)})
}

// The payload slot is written for None too, where the runtime left the bits zero.
func (e *emitter) storeOptionBits(sb *strings.Builder, dst midir.LocalID, present, bits string) {
	a := e.direct[dst]
	some, none := 0, 0
	for i, v := range a.Variants {
		if len(v.Payload) == 1 {
			some = i
		} else {
			none = i
		}
	}
	base := fmt.Sprintf("%%l%d", dst)
	has, tag := e.newTmp(), e.newTmp()
	fmt.Fprintf(sb, "  %s = icmp ne i32 %s, 0\n", has, present)
	fmt.Fprintf(sb, "  %s = select i1 %s, i32 %d, i32 %d\n", tag, has, some, none)
	fmt.Fprintf(sb, "  store %s zeroinitializer, ptr %s\n", a.Name, base)
	fmt.Fprintf(sb, "  store %s %s, ptr %s\n", adtTag, tag, e.tagPtr(sb, a, base))
	fld := a.Variants[some].Payload[0]
	fmt.Fprintf(sb, "  store %s %s, ptr %s\n", fld.llType(), e.fromBits(sb, fld.Ty, bits), e.slotPtr(sb, a, base, 0))
}
