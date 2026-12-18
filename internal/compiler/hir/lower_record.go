package hir

import (
	"fmt"

	"kigumi/internal/compiler/sem"
	"kigumi/internal/compiler/syntax"
)

// A spread lists the fields it fills, in declaration order, skipping every
// field the literal names explicitly or an earlier spread filled.
func (l *lowerer) record(n syntax.NodeID) *Expr {
	call := l.info.Calls[n]
	info := l.r.TypeDecl(call.Callee)
	out := l.node(n, Record)
	out.Ent = call.Callee
	set := make([]bool, len(info.Fields))
	subst := map[sem.EntityID]sem.TypeID{}
	for i, p := range info.Params {
		if i < len(call.Inst) {
			subst[p] = call.Inst[i]
		}
	}
	for en := range l.t.View(n).AsRecordLit().Fields().Views() {
		if en.Kind() != syntax.Spread {
			idx := l.r.Field(l.info.Uses[en.ID()]).Index
			set[idx] = true
		}
	}
	for en := range l.t.View(n).AsRecordLit().Fields().Views() {
		entry := en.ID()
		value := l.entryValue(en)
		re := &RecordEntry{Node: entry, Value: l.expr(value)}
		if en.Kind() != syntax.Spread {
			re.Index = l.r.Field(l.info.Uses[entry]).Index
			out.Entries = append(out.Entries, re)
			continue
		}
		re.Spread = true
		srcType := l.typeOf(value)
		if l.r.Types.Node(srcType).Kind == sem.KRef {
			srcType = l.r.Types.Node(srcType).Elem
		}
		srcEnt := l.r.Types.Node(srcType).Ent
		for i, fld := range info.Fields {
			sf := l.r.FindField(srcEnt, l.r.Entity(fld).Name)
			if sf == 0 {
				continue
			}
			if set[i] {
				re.Partial = true
				continue
			}
			re.Fields = append(re.Fields, SpreadField{Index: i, SrcIndex: l.r.Field(sf).Index, Type: l.r.Types.Subst(l.r.Entity(fld).Type, subst)})
			set[i] = true
		}
		out.Entries = append(out.Entries, re)
	}
	return out
}

func (l *lowerer) entryValue(entry syntax.View) syntax.NodeID {
	if entry.Kind() == syntax.Spread {
		return entry.AsSpread().Value().ID()
	}
	return entry.AsFieldInit().Value().ID()
}

// tupleLit reuses Record's shape over the checker's predeclared TupleN
// entity; each element sets the field at its position.
func (l *lowerer) tupleLit(n syntax.NodeID) *Expr {
	call := l.info.Calls[n]
	out := l.node(n, Record)
	out.Ent = call.Callee
	for i, iv := range l.t.List(n).Enumerate() {
		item := iv.ID()
		out.Entries = append(out.Entries, &RecordEntry{Node: item, Index: i, Value: l.expr(item)})
	}
	return out
}

// shellLit records the plan words: each text piece as a string, each
// interpolation as an argument; "|" separates commands.
func (l *lowerer) shellLit(n syntax.NodeID) *Expr {
	out := l.node(n, Shell)
	for i, cmd := range l.t.View(n).AsShellLit().Plan().Enumerate() {
		if i > 0 {
			out.Strs = append(out.Strs, "|")
		}
		for part := range cmd.AsShellCmd().Views() {
			word := part
			if part.Kind() == syntax.ShellRedirect {
				r := part.AsShellRedirect()
				out.Strs = append(out.Strs, fmt.Sprintf("r%d:%d", r.Op(), r.Fd()))
				word = r.Target().View
			} else if !l.shellArrayWord(word) {
				out.Strs = append(out.Strs, " ")
			}
			for piece := range word.AsShellWord().Views() {
				if piece.Kind() == syntax.ShellText {
					text := piece.AsShellText()
					if text.Quote() == syntax.ShellDouble && text.Start() == text.End() {
						continue
					}
					out.Strs = append(out.Strs, "="+syntax.DecodeShellText(l.t.File.Src[text.Start():text.End()], text.Quote()))
					continue
				}
				out.Strs = append(out.Strs, "$")
				out.Args = append(out.Args, l.expr(piece.AsShellInterp().Expr().ID()))
			}
		}
	}
	return out
}

func (l *lowerer) shellArrayWord(word syntax.View) bool {
	parts := word.AsShellWord()
	if parts.Len() != 1 || parts.At(0).Kind() != syntax.ShellInterp {
		return false
	}
	t := l.r.Types.Node(l.info.Types[parts.At(0).AsShellInterp().Expr().ID()])
	return t.Kind == sem.KNamed && t.Ent == l.r.Types.ArrayEnt()
}
