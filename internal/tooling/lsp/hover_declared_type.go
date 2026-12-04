package lsp

import (
	"kigumi/internal/compiler/sem"
	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/token"
	"kigumi/internal/toolchain/driver"
)

// declaredType is a field's type in canonical source form when it spells fn parameter names; empty otherwise.
func declaredType(res *sem.Result, e *sem.Entity) string {
	if e.File == 0 || e.Node == 0 || e.Kind != sem.EntField {
		return ""
	}
	t := res.Tree(e.File)
	typ := t.View(e.Node).AsField().Type().View
	if !typ.Valid() || !spellsParamNames(t, typ.Span()) {
		return ""
	}
	return driver.FormatType(t, typ.ID())
}

// spellsParamNames reports a `name:` inside sp, which only a named fn type parameter produces in a type.
func spellsParamNames(t *syntax.Tree, sp token.Span) bool {
	for i, tk := range t.Toks[:len(t.Toks)-1] {
		if tk.Span.Start >= sp.Start && tk.Span.End <= sp.End && tk.Kind == token.Ident && t.Toks[i+1].Kind == token.Colon {
			return true
		}
	}
	return false
}
