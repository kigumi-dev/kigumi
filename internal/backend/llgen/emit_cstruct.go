package llgen

import (
	"fmt"
	"strings"

	midir "kigumi/internal/compiler/mir/ir"
	"kigumi/internal/compiler/sem"
)

func (e *emitter) isCRecord(t sem.TypeID) bool {
	n := e.r.Types.Node(e.r.UnderlyingRepr(t))
	return n.Kind == sem.KNamed && e.r.Entity(n.Ent).File != 0 && e.r.TypeDecl(n.Ent).Layout != ""
}

// cRecordEnt is the canonical layout(C) record entity behind t, which may be
// a defined alias of one.
func (e *emitter) cRecordEnt(t sem.TypeID) sem.EntityID {
	return e.r.Types.Node(e.r.UnderlyingRepr(t)).Ent
}

// byValue calls go through the C shim because struct classification is
// the C compiler's job, not ours.
func (e *emitter) byValue(sig sem.TypeID) bool {
	sn := e.r.Types.Node(sig)
	if e.isCRecord(sn.Elem) {
		return true
	}
	for _, a := range sn.Args {
		if e.isCRecord(a) {
			return true
		}
	}
	return false
}

// cLayoutOf takes scalar sizes and alignments from the target (an i386 u64
// aligns to 4), and uses them unless packed (widened by an explicit align).
func (e *emitter) cLayoutOf(t sem.TypeID) (size, align int64) {
	tt := e.r.Types
	switch {
	case tt.IsNumeric(t):
		return int64(tt.CWidth(t) / 8), int64(tt.CAlign(t))
	case t == sem.TyBool:
		return 1, 1
	case t == sem.TyChar:
		return 4, 4
	case tt.Kind(t) == sem.KPtr || tt.IsCFn(t):
		p := int64(tt.PtrBits() / 8)
		return p, p
	}
	if elem, n, ok := e.fixedArrayShape(t); ok {
		es, ea := e.cLayoutOf(elem)
		return es * n, ea
	}
	if u := e.r.UnderlyingRepr(t); u != t {
		return e.cLayoutOf(u)
	}
	info := e.r.TypeDecl(tt.Node(t).Ent)
	packed := info.Layout == "packed"
	var off, maxAlign int64 = 0, 1
	for _, f := range info.Fields {
		fs, fa := e.cLayoutOf(e.r.Entity(f).Type)
		if packed {
			fa = 1
		}
		off = (off+fa-1)/fa*fa + fs
		maxAlign = max(maxAlign, fa)
	}
	maxAlign = max(maxAlign, info.Align)
	return (off + maxAlign - 1) / maxAlign * maxAlign, maxAlign
}

// recordSlot is the alloca spec for one C record: its C size, aligned to its
// own C alignment (the target's, not a fixed 16).
func recordSlot(size, align int64) string {
	return fmt.Sprintf("i8, i64 %d, align %d", size, max(align, 1))
}

// shimCall: extra are arguments the shim takes before the record pointers
// (a function pointer).
func (e *emitter) shimCall(sb *strings.Builder, shim string, sig sem.TypeID, extra, args []string) string {
	sn := e.r.Types.Node(sig)
	vals := append([]string{}, extra...)
	out := ""
	if e.isCRecord(sn.Elem) {
		size, align := e.cLayoutOf(sn.Elem)
		out = e.stackSlot(sb, recordSlot(size, align))
		vals = append(vals, "ptr "+out)
	}
	for i, pt := range sn.Args {
		if e.isCRecord(pt) {
			size, align := e.cLayoutOf(pt)
			b := e.stackSlot(sb, recordSlot(size, align))
			fmt.Fprintf(sb, "  call void %s(ptr %s, ptr %s)\n", e.cWriter(e.cRecordEnt(pt), 0), b, args[i])
			vals = append(vals, "ptr "+b)
			continue
		}
		ct := e.cType(pt)
		vals = append(vals, ct+e.cExt(pt)+" "+e.unbox(sb, args[i], pt, ct))
	}
	if out != "" {
		fmt.Fprintf(sb, "  call void @%s(%s)\n", shim, strings.Join(vals, ", "))
		return e.call(sb, strings.TrimPrefix(e.cReader(e.cRecordEnt(sn.Elem), 0), "@"), []string{"ptr " + out})
	}
	ret := e.cType(sn.Elem)
	if ret == "void" {
		fmt.Fprintf(sb, "  call void @%s(%s)\n", shim, strings.Join(vals, ", "))
		return e.call(sb, "rt_unit", nil)
	}
	raw := e.newTmp()
	fmt.Fprintf(sb, "  %s = call%s %s @%s(%s)\n", raw, e.cExt(sn.Elem), ret, shim, strings.Join(vals, ", "))
	return e.box(sb, raw, sn.Elem, ret)
}

// exportByval defines kg_export_<name>, the LLVM side of the C symbol the
// shim defines for an export(C) function whose records move by value.
func (e *emitter) exportByval(f *midir.Func) string {
	var sb strings.Builder
	sn := e.r.Types.Node(e.r.Fn(f.Ent).Sig)
	name := e.cName(f.Ent)
	outRet := e.isCRecord(sn.Elem)
	var params, vals []string
	if outRet {
		params = append(params, "ptr %out")
	}
	for i, pt := range sn.Args {
		ct := "ptr"
		if !e.isCRecord(pt) {
			ct = e.cType(pt)
		}
		params = append(params, fmt.Sprintf("%s %%a%d", ct, i))
	}
	ret := "void"
	if !outRet {
		ret = e.cType(sn.Elem)
	}
	fmt.Fprintf(&sb, "define%s %s @kg_export_%s(%s) {\nentry:\n", e.cExt(sn.Elem), ret, name, strings.Join(params, ", "))
	e.exportEnter(&sb, f)
	for i, pt := range sn.Args {
		a := fmt.Sprintf("%%a%d", i)
		if e.isCRecord(pt) && !deadParam(f, i) {
			vals = append(vals, "ptr "+e.call(&sb, strings.TrimPrefix(e.cReader(e.cRecordEnt(pt), 0), "@"), []string{"ptr " + a}))
			continue
		}
		vals = append(vals, e.exportArg(&sb, f, i, pt, a, e.cType(pt)))
	}
	switch {
	case outRet:
		r := e.newTmp()
		fmt.Fprintf(&sb, "  %s = call ptr %s(%s)\n", r, e.sym(f), strings.Join(vals, ", "))
		fmt.Fprintf(&sb, "  call void %s(ptr %%out, ptr %s)\n", e.cWriter(e.cRecordEnt(sn.Elem), 0), r)
		fmt.Fprintf(&sb, "  call void @rt_release(ptr %s)\n", r)
		e.exportLeave(&sb, f)
		sb.WriteString("  ret void\n}\n\n")
	case ret == "void":
		e.exportCall(&sb, f, vals, sn.Elem, ret)
		e.exportLeave(&sb, f)
		sb.WriteString("  ret void\n}\n\n")
	default:
		out := e.exportCall(&sb, f, vals, sn.Elem, ret)
		e.exportLeave(&sb, f)
		fmt.Fprintf(&sb, "  ret %s %s\n}\n\n", ret, out)
	}
	e.exportShim(f)
	return sb.String()
}
