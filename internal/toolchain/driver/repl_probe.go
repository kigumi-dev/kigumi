package driver

import (
	"kigumi/internal/compiler/sem"
	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/diag"
)

// onlySessionLetsUnused reports that every error is an unused-result check on a top-level cell `let`, which later cells read.
func onlySessionLetsUnused(res *sem.Result, tree *syntax.Tree, lets map[string]sem.EntityID) bool {
	at := map[[2]uint32]bool{}
	for _, ent := range lets {
		sp := tree.Span(res.Entity(ent).Node)
		at[[2]uint32{uint32(sp.Start), uint32(sp.End)}] = true
	}
	for _, d := range res.DiagnosticsAll() {
		if d.Severity != diag.Error {
			continue
		}
		sp := d.Loc.Span
		if d.Code != "E700" || d.Loc.Source != tree.File.ID || !at[[2]uint32{uint32(sp.Start), uint32(sp.End)}] {
			return false
		}
	}
	return true
}
