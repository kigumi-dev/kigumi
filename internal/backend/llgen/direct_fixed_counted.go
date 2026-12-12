package llgen

import (
	"fmt"
	"strings"

	midir "kigumi/internal/compiler/mir/ir"
)

// A drop runs from the last element down, the order an Array releases its own.
func (e *emitter) refFnArray(a *aggInfo, op string) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "define internal void %s(ptr %%v) {\nentry:\n", e.refSym(a, op))
	e.countLoop(&sb, a.Len, func(j string) {
		if op == refDrop {
			last := e.newTmp()
			fmt.Fprintf(&sb, "  %s = sub i64 %d, %s\n", last, a.Len-1, j)
			j = last
		}
		e.refElem(&sb, *a.Arr, op, e.elemAt(&sb, a, "%v", j))
	})
	sb.WriteString("  ret void\n}\n\n")
	return sb.String()
}

func (e *emitter) refElem(sb *strings.Builder, fld aggField, op, p string) {
	switch {
	case fld.Agg != nil && fld.Agg.counted():
		e.refCall(sb, fld.Agg, op, p)
	case fld.Ref:
		r := e.loadRef(sb, p)
		switch op {
		case refRetain:
			fmt.Fprintf(sb, "  call ptr @rt_retain(ptr %s)\n", r)
		case refDrop:
			fmt.Fprintf(sb, "  store i64 0, ptr %s\n  call void @rt_release(ptr %s)\n", p, r)
		default:
			c := e.newTmp()
			fmt.Fprintf(sb, "  %s = call ptr @%s(ptr %s)\n", c, map[string]string{refCopy: "rt_copy", refCopyMut: "rt_copy_mut"}[op], r)
			e.storeRef(sb, p, c)
		}
	}
}

func (e *emitter) setFixedElem(sb *strings.Builder, f *midir.Func, in midir.Inst, a *aggInfo) {
	fld := *a.Arr
	p := e.elemPtr(sb, f, in, a, in.Args[0], in.Args[1], !in.NoTrap)
	switch {
	case fld.Ref:
		v := e.load(sb, in.Args[2])
		if in.Copy {
			v = e.irb(sb).Call(rtCopy, vptr(v)).Text
		}
		old := e.loadRef(sb, p)
		e.storeRef(sb, p, v)
		e.dropCall(sb, f, rtRelease, old)
	case fld.Agg != nil && fld.Agg.counted():
		e.refCall(sb, fld.Agg, refDrop, p)
		copyAgg(sb, fld.Agg, p, aggPtr(in.Args[2]))
		if in.Copy {
			e.refCall(sb, fld.Agg, refCopy, p)
		}
	default:
		e.storeLeaf(sb, fld, p, in.Args[2])
	}
}

// iter.at retains the slot, at_ref lends it, at_move takes it and leaves a unit.
func (e *emitter) atFixedElem(sb *strings.Builder, f *midir.Func, in midir.Inst, a *aggInfo) {
	fld := *a.Arr
	p := e.elemPtr(sb, f, in, a, in.Args[0], in.Args[1], false)
	switch {
	case !fld.counts() || in.Str == "iter.at":
		e.loadLeaf(sb, f, fld, p, in.Dst)
	case in.Str == "iter.at_ref" && fld.Ref:
		e.store(sb, in.Dst, e.loadRef(sb, p))
	case in.Str == "iter.at_ref":
		copyAgg(sb, fld.Agg, aggPtr(in.Dst), p)
	case fld.Ref:
		e.store(sb, in.Dst, e.loadRef(sb, p))
		e.storeRef(sb, p, e.irb(sb).Call(rtUnit).Text)
	default:
		copyAgg(sb, fld.Agg, aggPtr(in.Dst), p)
		zeroAgg(sb, fld.Agg, p)
	}
}

func (e *emitter) fillCounted(sb *strings.Builder, f *midir.Func, a *aggInfo, in midir.Inst) {
	fld := *a.Arr
	zeroAgg(sb, a, aggPtr(in.Dst))
	if fld.Ref {
		v := e.load(sb, in.Args[0])
		e.countLoop(sb, a.Len, func(j string) {
			e.storeRef(sb, e.elemAt(sb, a, aggPtr(in.Dst), j), e.irb(sb).Call(rtCopy, vptr(v)).Text)
		})
		return
	}
	e.countLoop(sb, a.Len, func(j string) {
		p := e.elemAt(sb, a, aggPtr(in.Dst), j)
		copyAgg(sb, fld.Agg, p, aggPtr(in.Args[0]))
		e.refCall(sb, fld.Agg, refCopy, p)
	})
}

// The caller already retained every reference, so the val form takes them over as they are.
func (e *emitter) countedBoxFn(a *aggInfo) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "define internal ptr %s(ptr %%v) {\nentry:\n", e.aggBoxSym(a))
	fmt.Fprintf(&sb, "  %%o = call ptr @rt_fixed_vals(i64 %d)\n", a.Len)
	e.countLoop(&sb, a.Len, func(j string) {
		x := e.boxLeafAt(&sb, *a.Arr, e.elemAt(&sb, a, "%v", j))
		fmt.Fprintf(&sb, "  call void @rt_fixed_put(ptr %%o, ptr %s)\n", x)
	})
	sb.WriteString("  ret ptr %o\n}\n\n")
	return sb.String()
}

func (e *emitter) countedUnboxFn(a *aggInfo) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "define internal void %s(ptr %%d, ptr %%b) {\nentry:\n", e.aggUnboxSym(a))
	e.countLoop(&sb, a.Len, func(j string) {
		x := e.newTmp()
		fmt.Fprintf(&sb, "  %s = call ptr @rt_fixed_at(ptr %%b, i64 %s)\n", x, j)
		e.unboxLeafAt(&sb, *a.Arr, e.elemAt(&sb, a, "%d", j), x)
	})
	sb.WriteString("  ret void\n}\n\n")
	return sb.String()
}
