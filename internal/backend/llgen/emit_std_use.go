package llgen

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	opdef "kigumi/internal/compiler/mir/ops"
)

// stdUse is what the emitted code asks of rt_std_id: the ops it names by id
// and whether it names a std function by key (rt_std, rt_std_bind, rt_stditem_init).
type stdUse struct {
	ops     map[opdef.StdOpId]bool
	dynamic bool
	byID    bool
	perOp   bool
}

func (u *stdUse) add(op opdef.StdOpId) {
	if u.ops == nil {
		u.ops = map[opdef.StdOpId]bool{}
	}
	u.ops[op] = true
}

// stdIdCall emits rt_std_id for op into dst ("" takes a fresh register).
func (e *emitter) stdIdCall(sb *strings.Builder, dst string, op opdef.StdOpId, n int, arr string) string {
	e.std.add(op)
	e.std.byID = true
	if e.boxes != nil && opdef.Registry.Ops[op].ScalarBox != nil {
		e.boxes.primitives[e.at] = op
	}
	// Pointer-valued runtime primitives return an owned box even when the caller immediately unboxes it.
	if e.boxes != nil && opdef.Registry.Ops[op].Desc.Result == opdef.ClassSet(1<<opdef.ClassPtr) {
		e.boxes.made[boxSite{e.at, -1}] = true
	}
	if dst == "" {
		return e.irb(sb).Call(rtStdId, vi32(int(op)), vi32(n), vptr(arr)).Text
	}
	e.irb(sb).CallAs(dst, rtStdId, vi32(int(op)), vi32(n), vptr(arr))
	return dst
}

// stdKeyStr is the C string a keyed runtime call resolves at run time; the op it names stays compiled in.
func (e *emitter) stdKeyStr(key string) string {
	e.std.dynamic = true
	if op, ok := opdef.StdOpFor(key); ok {
		e.std.add(op)
	}
	return e.cstr(key)
}

// macros are the -D names that compile exactly the runtime's cases this use reaches.
func (u stdUse) macros() []string {
	out := []string{"KIGUMI_OP_SELECT"}
	if u.perOp {
		out = append(out, "KIGUMI_STD_PERFN")
	}
	if u.dynamic {
		out = append(out, "KIGUMI_STD_DYNAMIC")
	}
	for _, op := range slices.Sorted(maps.Keys(u.ops)) {
		out = append(out, OpMacro(opdef.Registry.Ops[op].Name))
	}
	return out
}

func stdOpSym(op opdef.StdOpId) string { return "@rt_std_op_" + opdef.Registry.Ops[op].Name }

// stdDispatchIR defines rt_std_id over the used ops only, so the runtime holds one function per op and the
// linker keeps just the ones a program reaches.
func (u stdUse) stdDispatchIR() string {
	if !u.perOp || len(u.ops) == 0 && !u.dynamic {
		return ""
	}
	var decls, cases, blocks strings.Builder
	for _, op := range slices.Sorted(maps.Keys(u.ops)) {
		name := strings.TrimPrefix(stdOpSym(op), "@")
		fmt.Fprintf(&decls, "declare ptr @%s(i32, ptr)\n", name)
		fmt.Fprintf(&cases, "    i32 %d, label %%op%d\n", int(op), int(op))
		fmt.Fprintf(&blocks, "op%d:\n  %%r%d = tail call ptr @%s(i32 %%n, ptr %%a)\n  ret ptr %%r%d\n", int(op), int(op), name, int(op))
	}
	if !u.byID && !u.dynamic {
		return decls.String()
	}
	return decls.String() + "declare ptr @rt_std_bad_op()\ndefine ptr @rt_std_id(i32 %op, i32 %n, ptr %a) {\nentry:\n  switch i32 %op, label %bad [\n" +
		cases.String() + "  ]\n" + blocks.String() + "bad:\n  %r = tail call ptr @rt_std_bad_op()\n  ret ptr %r\n}\n"
}

// definesStdID reports whether the module carries its own rt_std_id.
func (u stdUse) definesStdID() bool { return u.perOp && (u.byID || u.dynamic) }
