package sem

import (
	"slices"
	"strings"

	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/diag"
	"kigumi/internal/lang/token"
)

func (r *Result) File(t *syntax.Tree) *FileInfo {
	if id, ok := r.fileIndex[t]; ok {
		return &r.Files[id]
	}
	return nil
}

func (r *Result) TypeOf(t *syntax.Tree, n syntax.NodeID) TypeID {
	if f := r.File(t); f != nil && int(n) < len(f.Types) {
		return f.Types[n]
	}
	return 0
}

func (r *Result) EntityOf(t *syntax.Tree, n syntax.NodeID) EntityID {
	if f := r.File(t); f != nil && int(n) < len(f.Uses) {
		return f.Uses[n]
	}
	return 0
}

// Diagnostics returns a file's diagnostics sorted by position, errors first.
func (r *Result) Diagnostics(t *syntax.Tree) []diag.Diagnostic {
	f := r.File(t)
	if f == nil {
		return nil
	}
	return slices.Clone(f.Diags)
}

func (r *Result) HasErrors() bool {
	if r.replay != nil {
		return r.replay.hasErrors
	}
	if r.parseFailed {
		return true
	}
	for i := range r.Files {
		for _, d := range r.Files[i].Diags {
			if d.Severity == diag.Error {
				return true
			}
		}
	}
	return false
}

// FileOrder lists the checked files, non-std before std, each in FileID order.
func (r *Result) FileOrder() []FileID {
	out := make([]FileID, 0, len(r.Files))
	for _, std := range []bool{false, true} {
		for i := 1; i < len(r.Files); i++ {
			if r.Packages[r.Files[i].Pkg].Std == std {
				out = append(out, FileID(i))
			}
		}
	}
	return out
}

// EntityBefore orders entities by non-std before std, then by id.
func (r *Result) EntityBefore(a, b EntityID) bool {
	sa, sb := r.Packages[r.Entities[a].Pkg].Std, r.Packages[r.Entities[b].Pkg].Std
	if sa != sb {
		return sb
	}
	return a < b
}

// Render renders all diagnostics in file order; "" when clean.
func (r *Result) Render() string {
	if r.replay != nil {
		return r.replay.text
	}
	var sb strings.Builder
	for _, i := range r.FileOrder() {
		if t := r.Files[i].Tree; r.parseFailed && t != nil {
			sb.WriteString(diag.RenderAll(r, slices.DeleteFunc(slices.Clone(t.Diags), func(d diag.Diagnostic) bool { return d.Severity != diag.Error })))
		}
		sb.WriteString(diag.RenderAll(r, r.Files[i].Diags))
	}
	return sb.String()
}

// DiagnosticsAll lists every diagnostic Render prints, in the same order, for
// a caller that needs the structure rather than the text. A replayed result
// carries only its rendered text, so it lists nothing.
func (r *Result) DiagnosticsAll() []diag.Diagnostic {
	if r.replay != nil {
		return nil
	}
	var out []diag.Diagnostic
	for _, i := range r.FileOrder() {
		if t := r.Files[i].Tree; r.parseFailed && t != nil {
			out = append(out, slices.DeleteFunc(slices.Clone(t.Diags), func(d diag.Diagnostic) bool { return d.Severity != diag.Error })...)
		}
		out = append(out, r.Files[i].Diags...)
	}
	return out
}

// Source resolves a diagnostic location to one of the checked files, so
// notes may point into other files (diag.Sources).
func (r *Result) Source(id token.SourceID) *token.File { return r.sources.File(id) }

// EntityOfName resolves a predeclared (universe) name; tests use it.
func (r *Result) EntityOfName(name string) EntityID { return r.lookupUniverse(name) }
