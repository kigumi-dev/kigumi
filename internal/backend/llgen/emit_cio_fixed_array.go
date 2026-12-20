package llgen

import (
	"fmt"
	"strings"

	"kigumi/internal/compiler/sem"
)

func (e *emitter) descSym(ent sem.EntityID) string {
	x := e.r.Entity(ent)
	return sanitize(e.r.Packages[x.Pkg].Path + "." + x.Name)
}

// The C ABI treats FixedArray[elem, N] as inline elem[N].
func (e *emitter) fixedArrayShape(t sem.TypeID) (elem sem.TypeID, n int64, ok bool) {
	elem, n, ok = e.r.FixedElem(e.r.UnderlyingRepr(t))
	if !ok {
		return 0, 0, false
	}
	return e.r.UnderlyingRepr(elem), n, true
}

// A direct array of integers or floats the C side lays out at the same width has the bytes of its C form.
func (e *emitter) sameBytesAsC(t, elem sem.TypeID, es int64) (*aggInfo, bool) {
	a, ok := e.agg(t)
	if !ok || a.Arr == nil || a.Arr.Agg != nil || a.Arr.Ty == TI128 || !e.r.Types.IsNumeric(elem) || es != a.elemStride() {
		return nil, false
	}
	e.aggHelpers(a)
	return a, true
}

func (e *emitter) readFixedArray(sb *strings.Builder, base string, t, elem sem.TypeID, n, align int64) string {
	es, _ := e.cLayoutOf(elem)
	if a, ok := e.sameBytesAsC(t, elem, es); ok {
		out := e.irb(sb).Call(rtFixedRaw, vptr(e.felemSym(a)), vi64(int(n))).Text
		if a.Size > 0 {
			data := e.irb(sb).Call(rtFixedData, vptr(out)).Text
			copyAgg(sb, a, data, base)
		}
		return out
	}
	elemAlign := min(align, es)
	ct := e.cType(elem)
	// A bare alloca, not stackSlot/argArray: this shim has no entry block
	// for stackSlot's hoisting to collect into.
	items := e.newTmp()
	fmt.Fprintf(sb, "  %s = alloca [%d x ptr]\n", items, max(n, 1))
	for i := int64(0); i < n; i++ {
		at := e.newTmp()
		fmt.Fprintf(sb, "  %s = getelementptr i8, ptr %s, i64 %d\n", at, base, i*es)
		raw := e.newTmp()
		fmt.Fprintf(sb, "  %s = load %s, ptr %s, align %d\n", raw, ct, at, elemAlign)
		v := e.box(sb, raw, elem, ct)
		slot := e.newTmp()
		fmt.Fprintf(sb, "  %s = getelementptr [%d x ptr], ptr %s, i64 0, i64 %d\n  store ptr %s, ptr %s\n", slot, max(n, 1), items, i, v, slot)
	}
	return e.irb(sb).Call(rtFixed, vi64(int(n)), vptr(items)).Text
}

// writeFixedArray is the cWriter counterpart of readFixedArray.
func (e *emitter) writeFixedArray(sb *strings.Builder, base, arr string, t, elem sem.TypeID, n, align int64) {
	es, _ := e.cLayoutOf(elem)
	done := ""
	if a, ok := e.sameBytesAsC(t, elem, es); ok && a.Size > 0 {
		data := e.irb(sb).Call(rtFixedData, vptr(arr)).Text
		isRaw, fast, slow := e.newTmp(), e.label("rawc"), e.label("valc")
		done = e.label("donec")
		fmt.Fprintf(sb, "  %s = icmp ne ptr %s, null\n  br i1 %s, label %%%s, label %%%s\n%s:\n", isRaw, data, isRaw, fast, slow, fast)
		copyAgg(sb, a, base, data)
		fmt.Fprintf(sb, "  br label %%%s\n%s:\n", done, slow)
	}
	elemAlign := min(align, es)
	ct := e.cType(elem)
	for i := int64(0); i < n; i++ {
		item := e.irb(sb).Call(rtFixedAt, vptr(arr), vi64(int(i))).Text
		raw := e.unbox(sb, item, elem, ct)
		at := e.newTmp()
		fmt.Fprintf(sb, "  %s = getelementptr i8, ptr %s, i64 %d\n", at, base, i*es)
		fmt.Fprintf(sb, "  store %s %s, ptr %s, align %d\n", ct, raw, at, elemAlign)
		e.irb(sb).Call(rtRelease, vptr(item))
	}
	if done != "" {
		fmt.Fprintf(sb, "  br label %%%s\n%s:\n", done, done)
	}
}
