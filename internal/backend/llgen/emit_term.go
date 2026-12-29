package llgen

import (
	"fmt"
	"strings"

	midir "kigumi/internal/compiler/mir/ir"
)

func (e *emitter) term(sb *strings.Builder, t midir.Term) {
	switch t.Op {
	case midir.TermJump:
		fmt.Fprintf(sb, "  br label %%b%d\n", t.Targets[0])
	case midir.TermBranch:
		if info, ok := e.scalar[t.Args[0]]; ok && info.Ty == TI1 {
			c := e.loadNative(sb, t.Args[0])
			fmt.Fprintf(sb, "  br i1 %s, label %%b%d, label %%b%d\n", c.Text, t.Targets[0], t.Targets[1])
			return
		}
		v := e.load(sb, t.Args[0])
		c := e.irb(sb).Call(rtTruth, vptr(v)).Text
		fmt.Fprintf(sb, "  br i1 %s, label %%b%d, label %%b%d\n", c, t.Targets[0], t.Targets[1])
	case midir.TermReturn:
		e.unwindLeave(sb)
		if src, ok := e.crossSrc[t.Args[0]]; ok {
			e.irb(sb).Call(rtRelease, vptr(e.load(sb, src)))
		}
		if x, ok := e.countedX[t.Args[0]]; ok {
			e.dropCrossSource(sb, x, false)
		}
		if _, ok := e.ssig.ret(); ok {
			if _, reg := e.scalar[t.Args[0]]; !reg {
				sb.WriteString("  unreachable\n")
				return
			}
			fmt.Fprintf(sb, "  ret %s\n", e.loadNative(sb, t.Args[0]).Render())
			return
		}
		if e.sig != nil && e.sig.Ret != nil {
			e.returnAgg(sb, e.sig.Ret, t.Args[0])
			return
		}
		if info, ok := e.scalar[t.Args[0]]; ok {
			boxed, lit := e.litSlot(t.Args[0])
			if !lit {
				boxed = e.boxNative(sb, info, e.loadNative(sb, t.Args[0]))
			}
			fmt.Fprintf(sb, "  ret ptr %s\n", boxed)
			return
		}
		v := e.load(sb, t.Args[0])
		fmt.Fprintf(sb, "  ret ptr %s\n", v)
	default:
		sb.WriteString("  unreachable\n")
	}
}
