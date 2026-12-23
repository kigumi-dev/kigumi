package llgen

import (
	"fmt"
	"strings"

	midir "kigumi/internal/compiler/mir/ir"
)

func (e *emitter) addrDef(sb *strings.Builder, f *midir.Func, in midir.Inst) {
	dst := aggPtr(in.Dst)
	switch in.Op {
	case midir.OpField, midir.OpFieldMove:
		a := e.direct[in.Args[0]]
		fmt.Fprintf(sb, "  %s = getelementptr %s, ptr %s, i32 0, i32 %d\n", dst, a.Name, aggPtr(in.Args[0]), in.Index)
	case midir.OpIndex, midir.OpBuiltin:
		a := e.direct[in.Args[0]]
		p := e.elemPtr(sb, f, in, a, in.Args[0], in.Args[1], in.Op == midir.OpIndex && !in.NoTrap)
		fmt.Fprintf(sb, "  %s = getelementptr i8, ptr %s, i64 0\n", dst, p)
	default:
		fmt.Fprintf(sb, "  %s = getelementptr i8, ptr %s, i64 0\n", dst, aggPtr(in.Args[0]))
	}
}

func (e *emitter) addrParam(sb *strings.Builder, l midir.LocalID, i int) {
	fmt.Fprintf(sb, "  %s = getelementptr i8, ptr %%p%d, i64 0\n", aggPtr(l), i)
}

func (e *emitter) stbSym(a *aggInfo) string { return "@\"kg.stb." + a.Label + "\"" }

func (e *emitter) storeBack(sb *strings.Builder, a *aggInfo, box, src string) {
	e.aggHelpers(a)
	e.storeBackFn(a)
	fmt.Fprintf(sb, "  call void %s(ptr %s, ptr %s)\n", e.stbSym(a), box, src)
}

func (e *emitter) storeBackFn(a *aggInfo) {
	if e.stbDone[a.T] {
		return
	}
	e.stbDone[a.T] = true
	var sb strings.Builder
	fmt.Fprintf(&sb, "define internal void %s(ptr %%o, ptr %%v) {\nentry:\n", e.stbSym(a))
	sb.WriteString("  %r = call ptr @rt_deref(ptr %o)\n")
	if a.Arr != nil {
		e.storeBackArray(&sb, a)
	} else {
		for i, fld := range a.Fields {
			if fld.Unit {
				continue
			}
			p := e.fieldPtr(&sb, a, "%v", i)
			if inner := e.inPlaceAgg(fld); inner != nil {
				c := e.newTmp()
				fmt.Fprintf(&sb, "  %s = call ptr @rt_field(ptr %%r, i64 %d)\n", c, i)
				e.storeBack(&sb, inner, c, p)
				fmt.Fprintf(&sb, "  call void @rt_release(ptr %s)\n", c)
				continue
			}
			b := e.boxLeafAt(&sb, fld, p)
			fmt.Fprintf(&sb, "  call void @rt_setfield(ptr %%r, i64 %d, ptr %s)\n", i, b)
		}
	}
	sb.WriteString("  ret void\n}\n\n")
	e.helpers.WriteString(sb.String())
}

func (e *emitter) storeBackArray(sb *strings.Builder, a *aggInfo) {
	if a.Arr.Unit || a.Len == 0 {
		return
	}
	sb.WriteString("  %raw = call ptr @rt_fixed_data(ptr %r)\n  %israw = icmp ne ptr %raw, null\n  br i1 %israw, label %fast, label %slow\nfast:\n")
	copyAgg(sb, a, "%raw", "%v")
	sb.WriteString("  ret void\nslow:\n")
	e.countLoop(sb, a.Len, func(j string) {
		p := e.elemAt(sb, a, "%v", j)
		if inner := e.inPlaceAgg(*a.Arr); inner != nil {
			c := e.newTmp()
			fmt.Fprintf(sb, "  %s = call ptr @rt_fixed_at(ptr %%r, i64 %s)\n", c, j)
			e.storeBack(sb, inner, c, p)
			fmt.Fprintf(sb, "  call void @rt_release(ptr %s)\n", c)
			return
		}
		b := e.boxLeafAt(sb, *a.Arr, p)
		fmt.Fprintf(sb, "  call void @rt_fixed_set(ptr %%r, i64 %s, ptr %s)\n", j, b)
	})
}

// A nested record or array keeps its box, since a view into it may still be live, but only if its copies are always real:
// another value may share an immutable record's box.
func (e *emitter) inPlaceAgg(f aggField) *aggInfo {
	if f.Agg == nil || f.Agg.isAdt() || f.Agg.Clo != nil || !e.r.WritableInside(f.Agg.T) || e.r.WritableByParam(f.Agg.T) {
		return nil
	}
	return f.Agg
}
