package llgen

import (
	"strings"

	midir "kigumi/internal/compiler/mir/ir"
)

const foreignTLS = "@rt_foreign"

var posixTLSOS = map[string]bool{"linux": true, "darwin": true, "freebsd": true, "netbsd": true, "openbsd": true}

// A library keeps the call: initial-exec TLS in a dlopen'd .so can fail to load.
func (e *emitter) inlineForeign() bool {
	return e.p.Entry != nil && !e.freestanding && !e.library && posixTLSOS[e.layout.OS]
}

// The runtime calls its rt_sys_ overrides itself, so a panic under one has no foreign caller to protect.
func (e *emitter) framed(f *midir.Func) bool { return !isRuntimeHook(e.cName(f.Ent)) }

func (e *emitter) exportEnter(sb *strings.Builder, f *midir.Func) {
	if e.p.Entry == nil || e.library {
		sb.WriteString("  %kg.state = load atomic i32, ptr @kg.once acquire, align 4\n")
		sb.WriteString("  %kg.done = icmp eq i32 %kg.state, 2\n")
		sb.WriteString("  br i1 %kg.done, label %kg.ready, label %kg.cold\nkg.cold:\n")
		sb.WriteString("  call void @kg_init_once(i32 0, ptr null)\n  br label %kg.ready\nkg.ready:\n")
	}
	if !e.framed(f) {
		return
	}
	e.exportFrames = true
	if !e.inlineForeign() {
		e.irb(sb).CallAs("%kg.base", rtForeignEnter)
		return
	}
	if !e.foreignDeclared {
		e.foreignDeclared = true
		model := "global"
		if e.threads {
			model = "thread_local(initialexec) global"
		}
		e.helpers.WriteString(foreignTLS + " = external hidden " + model + " i32\n")
	}
	sb.WriteString("  %kg.base = load i32, ptr " + foreignTLS + ", align 4\n  %kg.next = add i32 %kg.base, 1\n  store i32 %kg.next, ptr " + foreignTLS + ", align 4\n")
}

func (e *emitter) exportLeave(sb *strings.Builder, f *midir.Func) {
	if !e.framed(f) {
		return
	}
	if e.inlineForeign() {
		sb.WriteString("  store i32 %kg.base, ptr " + foreignTLS + ", align 4\n")
		return
	}
	e.irb(sb).Call(rtForeignLeave, vi32text("%kg.base"))
}

func (e *emitter) initOnce() string {
	var sb strings.Builder
	sb.WriteString("@kg.once = internal global { i32, ptr } zeroinitializer\n")
	sb.WriteString("define internal void @kg_init_once(i32 %argc, ptr %argv) noinline cold {\n")
	e.irb(&sb).CallAs("%begin", rtOnceBegin, vptr("@kg.once"))
	sb.WriteString("  %first = icmp ne i32 %begin, 0\n  br i1 %first, label %run, label %out\nrun:\n")
	e.initRuntime(&sb, "%argc", "%argv")
	e.irb(&sb).Call(rtOnceEnd, vptr("@kg.once"))
	sb.WriteString("  br label %out\nout:\n  ret void\n}\n")
	return sb.String()
}
