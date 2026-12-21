package printer

import "kigumi/internal/compiler/syntax"

// wsCall prints a whitespace call in canonical parenthesized form.
func (p *printer) wsCall(id syntax.NodeID) {
	c := p.t.View(id).AsWsCall()
	p.expr(c.Callee().ID())
	p.callArgs(id, c.Callee().ID(), c.Args())
}

// breaksLines reports an expression the printer always lays out over several lines, however the source wrote it.
func (p *printer) breaksLines(v syntax.View) bool {
	switch v.Kind() {
	case syntax.RecordLit:
		if v.AsRecordLit().Fields().Len() != 1 {
			return true
		}
	case syntax.Block, syntax.IfExpr, syntax.IfLetExpr, syntax.MatchExpr, syntax.ForExpr, syntax.ComptimeExpr, syntax.UnsafeExpr, syntax.AsmExpr:
		return true
	}
	for c := range v.Children() {
		if p.breaksLines(c) {
			return true
		}
	}
	return false
}
