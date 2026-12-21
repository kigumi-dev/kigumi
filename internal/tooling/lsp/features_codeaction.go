package lsp

import (
	"context"
	"slices"
	"sort"
	"strings"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/diag"
	"kigumi/internal/lang/token"
	"kigumi/internal/toolchain/driver"
)

// CodeAction offers the fixes the checker attached to diagnostics that
// overlap the requested range, plus the source actions an editor asks for by
// kind: source.organizeImports removes the unused imports W100 marks and
// reformats the file, the same edit `fmt --fix` would make.
func (s *Server) CodeAction(ctx context.Context, p *protocol.CodeActionParams) ([]protocol.CommandOrCodeAction, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []protocol.CommandOrCodeAction{}
	want := func(k protocol.CodeActionKind) bool {
		if len(p.Context.Only) == 0 {
			return true
		}
		for _, only := range p.Context.Only {
			if only == k || only != "" && strings.HasPrefix(string(k), string(only)+".") {
				return true
			}
		}
		return false
	}
	snap := s.loadDocFresh(ctx, p.TextDocument.URI)
	if snap.mod == nil {
		return out, nil
	}
	t := snap.fileOf(uriToPath(p.TextDocument.URI))
	if t == nil {
		return out, nil
	}
	if want(protocol.CodeActionKindSourceOrganizeImports) {
		if action := s.organizeImports(snap, t, p.TextDocument.URI); action != nil {
			out = append(out, action)
		}
	}
	if !want(protocol.CodeActionKindQuickFix) {
		return out, nil
	}
	from, to := offset(t.File, p.Range.Start), offset(t.File, p.Range.End)
	kind := protocol.CodeActionKindQuickFix
	for _, d := range snap.diagnosticsOf(t.File.Name) {
		if d.Loc.Span.End < from || d.Loc.Span.Start > to {
			continue
		}
		fixes := append(slices.Clone(d.Fixes), autoImportFixes(snap, t, d)...)
		for _, group := range groupFixes(fixes) {
			edit := s.fixEdit(snap, t, p.TextDocument.URI, group)
			if len(edit) == 0 {
				continue
			}
			out = append(out, &protocol.CodeAction{
				Title:       group[0].Title,
				Kind:        &kind,
				Diagnostics: []protocol.Diagnostic{s.toDiagnostic(snap, t.File, d)},
				Edit:        s.workspaceEdit(edit),
			})
		}
	}
	return out, nil
}

// organizeImports removes the imports W100 reports as unused, then formats the
// result: one whole-document edit, since the formatter decides import order.
func (s *Server) organizeImports(snap *snapshot, t *syntax.Tree, doc uri.URI) *protocol.CodeAction {
	text := string(t.File.Src)
	fixed := applyFixes(text, unusedImportFixes(t, text, snap.diagnosticsOf(t.File.Name)))
	out, err := driver.Format(driver.Source{Path: uriToPath(doc), Src: []byte(fixed)})
	if err != nil || out == text {
		return nil
	}
	kind := protocol.CodeActionKindSourceOrganizeImports
	r := protocol.Range{End: position(fileOfText(text), token.Pos(len(text)))}
	return &protocol.CodeAction{
		Title: "Organize imports",
		Kind:  &kind,
		Edit:  s.workspaceEdit(map[uri.URI][]protocol.TextEdit{doc: {{Range: r, NewText: out}}}),
	}
}

// unusedImportFixes turns the W100 warnings into edits that remove just the
// unused names, keeping the used names of a selected import list and every
// comment between them. An import whose bindings are all unused loses the
// whole declaration.
func unusedImportFixes(t *syntax.Tree, text string, ds []diag.Diagnostic) []diag.Fix {
	var unused []token.Span
	for _, d := range ds {
		if d.Code != "W100" || d.Loc.Source != 0 && d.Loc.Source != t.File.ID {
			continue
		}
		unused = append(unused, d.Loc.Span)
	}
	var out []diag.Fix
	for v := range t.List(t.Root).Views() {
		if !v.Is(syntax.ImportDecl) || !overlapsAny(v.Span(), unused) {
			continue
		}
		binding := v.AsImportDecl().Binding()
		if binding.Kind() != syntax.List {
			out = append(out, removeLinesFix(t, text, v.Span()))
			continue
		}
		list := binding.AsList()
		kept := 0
		for i := range list.Len() {
			if !overlapsAny(t.View(list.ItemID(i)).Span(), unused) {
				kept++
			}
		}
		open, close := braceInterior(text, v.Span())
		if kept == 0 || open < 0 {
			out = append(out, removeLinesFix(t, text, v.Span()))
			continue
		}
		out = append(out, diag.Fix{
			Title:   "Remove unused import",
			Loc:     diag.At(t.File, token.Span{Start: token.Pos(open), End: token.Pos(close)}),
			NewText: pruneImportList(t, text, list, open, close, unused),
		})
	}
	return out
}

// pruneImportList deletes the unused names and one adjacent separator comma
// from the existing brace interior, preserving every other byte. Comments
// between names and their whitespace therefore stay where they were rather
// than being rebuilt from the surviving identifiers.
func pruneImportList(t *syntax.Tree, text string, list syntax.ListView, open, close int, unused []token.Span) string {
	if open >= close || close > len(text) {
		return ""
	}
	del := make([]bool, close-open)
	mark := func(start, end int) {
		start, end = max(start, open), min(end, close)
		for p := start; p < end; p++ {
			del[p-open] = true
		}
	}
	for i := range list.Len() {
		sp := t.View(list.ItemID(i)).Span()
		if !overlapsAny(sp, unused) {
			continue
		}
		mark(int(sp.Start), int(sp.End))
		// Drop the comma after the name when one exists before the next
		// item or the closing brace; otherwise the comma before it.
		to := token.Pos(close)
		if i+1 < list.Len() {
			to = t.View(list.ItemID(i + 1)).Span().Start
		}
		if c, ok := findComma(t, sp.End, to, false); ok {
			mark(int(c.Start), int(c.End))
			for p := int(c.End); p < close && (text[p] == ' ' || text[p] == '\t'); p++ {
				mark(p, p+1)
			}
			continue
		}
		from := token.Pos(open)
		if i > 0 {
			from = t.View(list.ItemID(i - 1)).Span().End
		}
		if c, ok := findComma(t, from, sp.Start, true); ok {
			mark(int(c.Start), int(c.End))
			// On one line drop the blanks the comma left behind too, so
			// the survivor keeps its single separating space.
			if !strings.ContainsRune(text[c.End:sp.Start], '\n') {
				for p := int(sp.Start); p > int(c.End) && (text[p-1] == ' ' || text[p-1] == '\t'); p-- {
					mark(p-1, p)
				}
			}
		}
	}
	var b strings.Builder
	b.Grow(close - open)
	for p := open; p < close; p++ {
		if !del[p-open] {
			b.WriteByte(text[p])
		}
	}
	return b.String()
}

// findComma returns the first or last comma token fully inside [from, to).
func findComma(t *syntax.Tree, from, to token.Pos, last bool) (token.Span, bool) {
	var found token.Span
	ok := false
	for _, tok := range t.Toks {
		if tok.Kind != token.Comma || tok.Start < from || tok.End > to {
			continue
		}
		if !ok || last && tok.Start > found.Start || !last && tok.Start < found.Start {
			found, ok = tok.Span, true
		}
	}
	return found, ok
}

// removeLinesFix removes an import declaration, keeping executable code that
// shares its line.
func removeLinesFix(t *syntax.Tree, text string, sp token.Span) diag.Fix {
	start, declEnd := int(sp.Start), int(sp.End)
	if start > len(text) {
		start = len(text)
	}
	if declEnd > len(text) {
		declEnd = len(text)
	}
	lineStart := start
	for lineStart > 0 && text[lineStart-1] != '\n' {
		lineStart--
	}
	lineEnd := declEnd
	for lineEnd < len(text) && text[lineEnd] != '\n' {
		lineEnd++
	}
	after := declEnd
	for after < lineEnd {
		if text[after] == ' ' || text[after] == '\t' || text[after] == '\r' {
			after++
			continue
		}
		if strings.HasPrefix(text[after:lineEnd], "//") {
			after = lineEnd
			break
		}
		if strings.HasPrefix(text[after:lineEnd], "/*") {
			end := strings.Index(text[after+2:lineEnd], "*/")
			if end < 0 {
				after = lineEnd
				break
			}
			after += end + 4
			continue
		}
		break
	}
	sepEnd := after
	if after < lineEnd && text[after] == ';' {
		sepEnd = after + 1
		for sepEnd < lineEnd && (text[sepEnd] == ' ' || text[sepEnd] == '\t' || text[sepEnd] == '\r') {
			sepEnd++
		}
	}
	rest := text[sepEnd:lineEnd]
	prefixOnly := strings.TrimLeft(text[lineStart:start], " \t") == ""
	trailingOnly := strings.TrimLeft(rest, " \t\r") == "" || strings.HasPrefix(strings.TrimLeft(rest, " \t\r"), "//")
	if prefixOnly && trailingOnly {
		if lineEnd < len(text) && text[lineEnd] == '\n' {
			lineEnd++
		}
		return diag.Fix{Title: "Remove unused import", Loc: diag.At(t.File, token.Span{Start: token.Pos(lineStart), End: token.Pos(lineEnd)})}
	}
	editStart, editEnd := start, sepEnd
	if prefixOnly {
		editStart = lineStart
	}
	if sepEnd == declEnd {
		editEnd = declEnd
	}
	return diag.Fix{Title: "Remove unused import", Loc: diag.At(t.File, token.Span{Start: token.Pos(editStart), End: token.Pos(editEnd)})}
}

// braceInterior returns the byte offsets just inside the braces of a selected
// import list; open is one past '{' and close is the '}' itself.
func braceInterior(text string, sp token.Span) (open, close int) {
	if int(sp.Start) >= len(text) || int(sp.End) > len(text) {
		return -1, -1
	}
	inner := text[sp.Start:sp.End]
	i := strings.IndexByte(inner, '{')
	j := strings.LastIndexByte(inner, '}')
	if i < 0 || j < i {
		return -1, -1
	}
	return int(sp.Start) + i + 1, int(sp.Start) + j
}

func overlapsAny(sp token.Span, spans []token.Span) bool {
	for _, o := range spans {
		if o.Start < sp.End && sp.Start < o.End {
			return true
		}
	}
	return false
}

// applyFixes applies non-overlapping fixes right to left.
func applyFixes(text string, fixes []diag.Fix) string {
	type edit struct {
		start, end int
		text       string
	}
	var edits []edit
	for _, f := range fixes {
		start, end := int(f.Loc.Span.Start), int(f.Loc.Span.End)
		if start < 0 || end < start || end > len(text) {
			continue
		}
		edits = append(edits, edit{start, end, f.NewText})
	}
	sort.Slice(edits, func(i, j int) bool {
		if edits[i].start != edits[j].start {
			return edits[i].start > edits[j].start
		}
		return edits[i].end > edits[j].end
	})
	last := len(text) + 1
	for _, e := range edits {
		if e.end > last {
			continue
		}
		text = text[:e.start] + e.text + text[e.end:]
		last = e.start
	}
	return text
}

// groupFixes merges fixes of one title that edit different files, so a fix
// spanning several files is one action; two fixes of one file stay alternatives.
func groupFixes(fixes []diag.Fix) [][]diag.Fix {
	var out [][]diag.Fix
next:
	for _, f := range fixes {
		for i, g := range out {
			if g[0].Title == f.Title && !slices.ContainsFunc(g, func(o diag.Fix) bool { return o.Loc.Source == f.Loc.Source }) {
				out[i] = append(g, f)
				continue next
			}
		}
		out = append(out, []diag.Fix{f})
	}
	return out
}

// fixEdit turns a fix group into per-file edits, leaving out files the
// editor must not change (std, dependencies, generated code).
func (s *Server) fixEdit(snap *snapshot, t *syntax.Tree, doc uri.URI, group []diag.Fix) map[uri.URI][]protocol.TextEdit {
	changes := map[uri.URI][]protocol.TextEdit{}
	for _, fix := range group {
		target := s.fileOf(snap, t.File, fix.Loc)
		if o, ok := snap.originOf(target.Name); ok && !o.editable {
			continue
		}
		editURI := doc
		if target != t.File {
			editURI = uri.File(s.pathOfFile(snap, target.Name))
		}
		changes[editURI] = append(changes[editURI], protocol.TextEdit{Range: spanRange(target, fix.Loc.Span), NewText: fix.NewText})
	}
	return changes
}
