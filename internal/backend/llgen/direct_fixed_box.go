package llgen

import (
	"fmt"
	"strings"
)

func (e *emitter) felemSym(a *aggInfo) string { return "@\"kg.felem." + a.Label + "\"" }

func (a *aggInfo) elemStride() int64 {
	s, al := fieldBytes(*a.Arr)
	return roundUp(s, al)
}

// The descriptor lets runtime code that cannot see the element type read and write a raw payload slot.
func (e *emitter) felemDesc(a *aggInfo) string {
	var sb strings.Builder
	boxFn, storeFn := "@\"kg.felem.box."+a.Label+"\"", "@\"kg.felem.store."+a.Label+"\""
	fmt.Fprintf(&sb, "%s = internal constant { i32, ptr, ptr } { i32 %d, ptr %s, ptr %s }\n\n", e.felemSym(a), a.elemStride(), boxFn, storeFn)
	fmt.Fprintf(&sb, "define internal ptr %s(ptr %%p) {\nentry:\n", boxFn)
	fmt.Fprintf(&sb, "  ret ptr %s\n}\n\n", e.boxLeafAt(&sb, *a.Arr, "%p"))
	fmt.Fprintf(&sb, "define internal void %s(ptr %%p, ptr %%b) {\nentry:\n", storeFn)
	e.unboxLeafAt(&sb, *a.Arr, "%p", "%b")
	sb.WriteString("  ret void\n}\n\n")
	return sb.String()
}

// The val form holds the same bytes as the direct one, so crossing is one copy; erased code asks the descriptor.
func (e *emitter) arrBoxFn(a *aggInfo) string {
	if a.counted() {
		return e.countedBoxFn(a)
	}
	var sb strings.Builder
	sb.WriteString(e.felemDesc(a))
	fmt.Fprintf(&sb, "define internal ptr %s(ptr %%v) {\nentry:\n", e.aggBoxSym(a))
	fmt.Fprintf(&sb, "  %%o = call ptr @rt_fixed_raw(ptr %s, i64 %d)\n", e.felemSym(a), a.Len)
	if a.Size > 0 {
		sb.WriteString("  %d = call ptr @rt_fixed_data(ptr %o)\n")
		copyAgg(&sb, a, "%d", "%v")
	}
	sb.WriteString("  ret ptr %o\n}\n\n")
	return sb.String()
}

// An array built by code that knew its element type as vals has no raw payload to copy.
func (e *emitter) arrUnboxFn(a *aggInfo) string {
	if a.counted() {
		return e.countedUnboxFn(a)
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "define internal void %s(ptr %%d, ptr %%b) {\nentry:\n", e.aggUnboxSym(a))
	if f := *a.Arr; !f.Unit && a.Len > 0 {
		sb.WriteString("  %raw = call ptr @rt_fixed_data(ptr %b)\n  %israw = icmp ne ptr %raw, null\n  br i1 %israw, label %fast, label %slow\nfast:\n")
		copyAgg(&sb, a, "%d", "%raw")
		sb.WriteString("  ret void\nslow:\n")
		e.countLoop(&sb, a.Len, func(j string) {
			x := e.newTmp()
			fmt.Fprintf(&sb, "  %s = call ptr @rt_fixed_at(ptr %%b, i64 %s)\n", x, j)
			e.unboxLeafAt(&sb, f, e.elemAt(&sb, a, "%d", j), x)
		})
	}
	sb.WriteString("  ret void\n}\n\n")
	return sb.String()
}
