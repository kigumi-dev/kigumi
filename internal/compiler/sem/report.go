package sem

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/diag"
	"kigumi/internal/lang/token"
)

// Code is one diagnostic kind: a stable number, catalog name, and message template.
type Code struct {
	Num      string
	Name     string
	Template string
	Help     string
	Detail   string
}

var codeByName = map[string]Code{}
var codes []Code

func defineCode(num, name, template string) Code {
	c := Code{Num: num, Name: name, Template: template}
	if i := helpSplit(template); i >= 0 {
		c.Template, c.Help = template[:i], template[i+2:]
	}
	codeByName[name] = c
	codes = append(codes, c)
	return c
}

// Codes lists the catalog errors first, each by number, for `kigumi explain`; definition order would follow file names.
func Codes() []Code {
	out := append([]Code{}, codes...)
	for i := range out {
		out[i].Detail = codeDetails[out[i].Num]
	}
	slices.SortFunc(out, func(a, b Code) int {
		if c := cmp.Compare(a.Num[0], b.Num[0]); c != 0 {
			return c
		}
		return cmp.Compare(codeNumber(a.Num), codeNumber(b.Num))
	})
	return out
}

func codeNumber(num string) int {
	n, _ := strconv.Atoi(num[1:])
	return n
}

func HelpOf(num string) string {
	for _, c := range codes {
		if c.Num == num {
			return c.Help
		}
	}
	return ""
}

// CodeByName looks a code up by its catalog name; tests use it.
func CodeByName(name string) (Code, bool) {
	c, ok := codeByName[name]
	return c, ok
}

// diagKey dedups one code at one position, but only for the same message:
// two subjects reported at one node are two diagnostics.
type diagKey struct {
	file  FileID
	start token.Pos
	code  string
	msg   string
}

func (r *Result) loc(f FileID, span token.Span) diag.Location {
	return diag.At(r.Files[f].Tree.File, span)
}

func (r *Result) removeImportDecl(f FileID, n syntax.NodeID) diag.Fix {
	t := r.Files[f].Tree
	return removeDeclFix(t, string(t.File.Src), t.Span(n))
}

// removeDeclFix removes an import declaration and the separator after it,
// keeping executable statements that share the line.
func removeDeclFix(t *syntax.Tree, text string, sp token.Span) diag.Fix {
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

func overlapsAny(sp token.Span, spans []token.Span) bool {
	for _, o := range spans {
		if o.Start < sp.End && sp.Start < o.End {
			return true
		}
	}
	return false
}

// removeNodeGap deletes n and the horizontal whitespace after it, so removing
// a `pub` prefix leaves the following modifier or name at the same column.
func (r *Result) removeNodeGap(f FileID, n syntax.NodeID, title string) diag.Fix {
	t := r.Files[f].Tree
	sp := t.Span(n)
	if t.Kind(n) == syntax.Visibility {
		sp = t.VisibilitySpan(n)
	}
	src := t.File.Src
	end := int(sp.End)
	for end < len(src) && (src[end] == ' ' || src[end] == '\t') {
		end++
	}
	return diag.Fix{Title: title, Loc: diag.At(t.File, token.Span{Start: sp.Start, End: token.Pos(end)})}
}

func (r *Result) insertAt(f FileID, tok uint32, title, text string) diag.Fix {
	start := r.Files[f].Tree.Toks[tok].Span.Start
	return diag.Fix{Title: title, Loc: diag.At(r.Files[f].Tree.File, token.Span{Start: start, End: start}), NewText: text}
}

func (r *Result) errTok(f FileID, tok uint32, c Code, args ...any) bool {
	if f == 0 || r.suppressed(args) {
		return false
	}
	d, ok := r.diagSpan(f, r.Files[f].Tree.Toks[tok].Span, c, args...)
	if ok {
		r.emitDiag(f, d)
	}
	return ok
}

// notes carry no code and are never suppressed on their own.
func (r *Result) noteText(template string, args ...any) string { return r.fill(template, args) }

func (r *Result) emit() {
	for i := range r.Files {
		slices.SortStableFunc(r.Files[i].Diags, func(a, b diag.Diagnostic) int {
			return cmp.Or(cmp.Compare(a.Loc.Span.Start, b.Loc.Span.Start), cmp.Compare(a.Severity, b.Severity))
		})
	}
}

// helpSplit finds the `; ` that starts a template's help, skipping one inside backticks such as `[T; N]`.
func helpSplit(template string) int {
	quoted := false
	for i := 0; i+1 < len(template); i++ {
		switch {
		case template[i] == '`':
			quoted = !quoted
		case !quoted && template[i] == ';' && template[i+1] == ' ':
			return i
		}
	}
	return -1
}
