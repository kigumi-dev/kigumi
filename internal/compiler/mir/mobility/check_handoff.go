package mobility

import (
	"kigumi/internal/compiler/mir"
	midir "kigumi/internal/compiler/mir/ir"
	opdef "kigumi/internal/compiler/mir/ops"
	"kigumi/internal/compiler/sem"
	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/diag"
)

// CheckHandoff rejects an explicit cross-executor handoff of a future the
// compiler pinned to one executor; one it cannot trace is left to run time.
func CheckHandoff(p *mir.Program) {
	want, ok := opdef.StdOpIdOf("TASK_HANDOFF")
	if !ok {
		return
	}
	for _, f := range p.AllFuncs() {
		hasHandoff := false
		for _, blk := range f.Blocks {
			for _, in := range blk.Insts {
				id, has := in.StdOp()
				hasHandoff = hasHandoff || has && id == want
			}
		}
		if !hasHandoff {
			continue
		}
		inputs := futureBlockInputs(f, nil)
		for b, blk := range f.Blocks {
			t := inputs[b].clone()
			if t == nil {
				continue
			}
			for _, in := range blk.Insts {
				t.note(in, nil)
				id, has := in.StdOp()
				if !has || id != want || len(in.Args) < 2 {
					continue
				}
				for _, source := range t.fact(in.Args[1]).sources() {
					if source.kind == futureBody && p.R.Fn(source.ent).Mobility == sem.MobilityExecutorBound {
						emitHandoffDiag(p, f, in.Node, p.R.Fn(source.ent))
						break
					}
				}
			}
		}
	}
}

func emitHandoffDiag(p *mir.Program, f *midir.Func, node syntax.NodeID, bound *sem.FnInfo) {
	c, ok := sem.CodeByName("handoff-executor-bound")
	if !ok {
		return
	}
	if node == 0 {
		node = p.R.Entity(f.Ent).Node
	}
	msg := sem.FillTemplate(c.Template, bound.BoundBy)
	if c.Help != "" {
		msg += "; " + c.Help
	}
	t := p.R.Tree(f.File)
	d := diag.Diagnostic{Severity: diag.Error, Loc: diag.At(t.File, t.Span(node)), Msg: msg, Code: c.Num}
	if rs := bound.BoundRead; rs.Closure != 0 {
		x, cl := p.R.Entity(rs.Local), p.R.Entity(rs.Closure)
		note := "`" + x.Name + "`, a `" + p.R.TypeString(x.Type) + "` that is not Sync, is read in place by this closure, which is handed to another task"
		d.Notes = append(d.Notes, diag.Diagnostic{Severity: diag.Note, Loc: diag.At(p.R.Tree(cl.File).File, p.R.Tree(cl.File).Span(cl.Node)), Msg: note})
	}
	f.Diags = append(f.Diags, d)
}
