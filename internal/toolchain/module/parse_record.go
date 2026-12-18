package module

import (
	"fmt"
	"slices"

	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/diag"
	"kigumi/internal/lang/token"
)

// Record is one top-level Record literal of a manifest-like file.
type Record struct {
	Kind        string
	Fields      map[string]string
	StringLists map[string][]string
	Span        token.Span
}

// ParseRecords reads the top-level record literals of f. allowed maps each
// record kind to its string fields; "name" is required where it is a field.
func ParseRecords(f *token.File, allowed map[string][]string) ([]Record, []diag.Diagnostic) {
	return ParseRecordsWithStringLists(f, allowed, nil)
}

func ParseRecordsWithStringLists(f *token.File, allowed, lists map[string][]string) ([]Record, []diag.Diagnostic) {
	t := syntax.Parse(f)
	root := t.List(t.Root)
	recs, ds := recordsWithLists(t, root, root.Len(), allowed, lists)
	return recs, append(append([]diag.Diagnostic{}, t.Diags...), ds...)
}

// recordsOf decodes the first n top-level statements of an already parsed
// tree (a manifest file, or the leading records of a script).
func recordsOf(t *syntax.Tree, stmts syntax.ListView, n int, allowed map[string][]string) ([]Record, []diag.Diagnostic) {
	return recordsWithLists(t, stmts, n, allowed, nil)
}

func recordsWithLists(t *syntax.Tree, stmts syntax.ListView, n int, allowed, lists map[string][]string) ([]Record, []diag.Diagnostic) {
	var ds []diag.Diagnostic
	var recs []Record
	for i := range n {
		st := stmts.At(i)
		span := st.Span()
		if st.Kind() != syntax.ExprStmt || st.AsExprStmt().Expr().Kind() != syntax.RecordLit {
			ds = append(ds, diag.Errorf(diag.Location{Span: span}, "expected a record such as `Require { name: \"x\", version: \"v1.0.0\" }`"))
			continue
		}
		lit := st.AsExprStmt().Expr().AsRecordLit()
		head := lit.Head()
		kind := head.Tok().Text()
		fields, ok := allowed[kind]
		if head.Kind() != syntax.Ident || !ok {
			ds = append(ds, diag.Errorf(diag.Location{Span: head.Span()}, fmt.Sprintf("unknown record %s", kind)))
			continue
		}
		// Braces inside strings and comments must not end the record.
		if end, ok := recordCloseEnd(t, lit.Open().Index()); ok && end > span.End {
			span.End = end
		}
		r := Record{Kind: kind, Fields: map[string]string{}, StringLists: map[string][]string{}, Span: span}
		for e := range lit.Fields().IDs() {
			ds = r.field(t, e, fields, lists[kind], ds)
		}
		if r.Fields["name"] == "" && slices.Contains(fields, "name") {
			ds = append(ds, diag.Errorf(diag.Location{Span: span}, fmt.Sprintf("%s needs a name", kind)))
		}
		recs = append(recs, r)
	}
	return recs, ds
}

func recordCloseEnd(t *syntax.Tree, open uint32) (token.Pos, bool) {
	if int(open) >= len(t.Toks) || t.Toks[open].Kind != token.LBrace {
		return 0, false
	}
	depth := 0
	for i := int(open); i < len(t.Toks); i++ {
		switch t.Toks[i].Kind {
		case token.LBrace:
			depth++
		case token.RBrace:
			depth--
			if depth == 0 {
				return t.Toks[i].Span.End, true
			}
		case token.EOF:
			return 0, false
		}
	}
	return 0, false
}

func (r *Record) field(t *syntax.Tree, e syntax.NodeID, allowed, lists []string, ds []diag.Diagnostic) []diag.Diagnostic {
	if t.Kind(e) != syntax.FieldInit {
		return append(ds, diag.Errorf(diag.Location{Span: t.Span(e)}, "manifest records take `field: \"value\"` entries only"))
	}
	entry := t.View(e).AsFieldInit()
	name := entry.Name().Text()
	isList := slices.Contains(lists, name)
	if !slices.Contains(allowed, name) && !isList {
		return append(ds, diag.Errorf(diag.Location{Span: t.Span(e)}, fmt.Sprintf("%s has no field %s", r.Kind, name)))
	}
	_, dupString := r.Fields[name]
	_, dupList := r.StringLists[name]
	if dupString || dupList {
		return append(ds, diag.Errorf(diag.Location{Span: t.Span(e)}, fmt.Sprintf("field %s given twice", name)))
	}
	val := entry.Value().ID()
	if isList {
		values, ok := plainStringList(t, val)
		if !ok {
			return append(ds, diag.Errorf(diag.Location{Span: t.Span(val)}, fmt.Sprintf("%s must be an array of plain string literals", name)).WithHelp(`write a list such as ["cc", "-O2"]`))
		}
		r.StringLists[name] = values
		return ds
	}
	s, ok := plainString(t, val)
	if !ok {
		return append(ds, diag.Errorf(diag.Location{Span: t.Span(val)}, fmt.Sprintf("%s must be a plain string literal", name)))
	}
	r.Fields[name] = s
	return ds
}

// plainString decodes a string literal without interpolation.
func plainString(t *syntax.Tree, n syntax.NodeID) (string, bool) {
	if t.Kind(n) != syntax.StringLit {
		return "", false
	}
	out := ""
	for _, p := range t.StringParts(n) {
		if p.Expr != 0 {
			return "", false
		}
		out += syntax.DecodeString(string(t.File.Src[p.Text.Start:p.Text.End]))
	}
	return out, true
}
