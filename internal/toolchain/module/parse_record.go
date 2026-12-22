package module

import (
	"fmt"
	"slices"

	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/diag"
	"kigumi/internal/lang/token"
)

// Record is one Record literal of a manifest-like file. Fields hold plain
// string values, StringLists hold string-array values, and Nested holds
// parsed record-valued fields such as Toolchain.kigumi.
type Record struct {
	Kind        string
	Fields      map[string]string
	StringLists map[string][]string
	Nested      map[string]Record
	Span        token.Span
}

// RecordSpec describes one record kind's allowed fields. Nested maps a field
// name to the record literal accepted for that field.
type RecordSpec struct {
	Fields []string
	Lists  []string
	Nested map[string]RecordSpec
	// Head is the record literal head accepted for a nested record. Empty
	// accepts the field name verbatim.
	Head string
}

// ParseRecords reads the top-level record literals of f. allowed maps each
// record kind to its string fields.
func ParseRecords(f *token.File, allowed map[string][]string) ([]Record, []diag.Diagnostic) {
	return ParseRecordsWithStringLists(f, allowed, nil)
}

func ParseRecordsWithStringLists(f *token.File, allowed, lists map[string][]string) ([]Record, []diag.Diagnostic) {
	t := syntax.Parse(f)
	root := t.List(t.Root)
	recs, ds := recordsWithLists(t, root, root.Len(), allowed, lists)
	return recs, append(append([]diag.Diagnostic{}, t.Diags...), ds...)
}

// ParseRecordsWithSpec decodes records with nested record-valued fields.
func ParseRecordsWithSpec(f *token.File, specs map[string]RecordSpec) ([]Record, []diag.Diagnostic) {
	t := syntax.Parse(f)
	root := t.List(t.Root)
	recs, ds := recordsWithSpec(t, root, root.Len(), specs)
	return recs, append(append([]diag.Diagnostic{}, t.Diags...), ds...)
}

func specsFromStrings(allowed, lists map[string][]string) map[string]RecordSpec {
	specs := make(map[string]RecordSpec, len(allowed))
	for kind, fields := range allowed {
		specs[kind] = RecordSpec{Fields: fields, Lists: lists[kind]}
	}
	return specs
}

// recordsOf decodes the first n top-level statements of an already parsed
// tree (a manifest file, or the leading records of a script).
func recordsOf(t *syntax.Tree, stmts syntax.ListView, n int, allowed map[string][]string) ([]Record, []diag.Diagnostic) {
	return recordsWithLists(t, stmts, n, allowed, nil)
}

func recordsWithLists(t *syntax.Tree, stmts syntax.ListView, n int, allowed, lists map[string][]string) ([]Record, []diag.Diagnostic) {
	return recordsWithSpec(t, stmts, n, specsFromStrings(allowed, lists))
}

func recordsWithSpec(t *syntax.Tree, stmts syntax.ListView, n int, specs map[string]RecordSpec) ([]Record, []diag.Diagnostic) {
	var ds []diag.Diagnostic
	var recs []Record
	for i := range n {
		st := stmts.At(i)
		span := st.Span()
		if st.Kind() != syntax.ExprStmt || st.AsExprStmt().Expr().Kind() != syntax.RecordLit {
			ds = append(ds, diag.Errorf(diag.Location{Span: span}, "expected a record such as `Require { name: \"x\", version: \"v1.0.0\" }`"))
			continue
		}
		expr := st.AsExprStmt().Expr().ID()
		lit := st.AsExprStmt().Expr().AsRecordLit()
		head := lit.Head()
		kind := head.Tok().Text()
		spec, ok := specs[kind]
		if head.Kind() != syntax.Ident || !ok {
			ds = append(ds, diag.Errorf(diag.Location{Span: head.Span()}, fmt.Sprintf("unknown record %s", kind)))
			continue
		}
		span = recordSpan(t, expr, span)
		r, rds := decodeRecord(t, expr, kind, spec, span)
		ds = append(ds, rds...)
		if r.Fields["name"] == "" && slices.Contains(spec.Fields, "name") {
			ds = append(ds, diag.Errorf(diag.Location{Span: span}, fmt.Sprintf("%s needs a name", kind)))
		}
		recs = append(recs, r)
	}
	return recs, ds
}

// recordSpan extends a statement span through the matching closing brace.
func recordSpan(t *syntax.Tree, node syntax.NodeID, span token.Span) token.Span {
	lit := t.View(node).AsRecordLit()
	if end, ok := recordCloseEnd(t, lit.Open().Index()); ok && end > span.End {
		span.End = end
	}
	return span
}

// decodeRecord decodes one record literal node whose kind has already matched
// spec. It is shared by top-level and nested records.
func decodeRecord(t *syntax.Tree, node syntax.NodeID, kind string, spec RecordSpec, span token.Span) (Record, []diag.Diagnostic) {
	lit := t.View(node).AsRecordLit()
	r := Record{Kind: kind, Fields: map[string]string{}, StringLists: map[string][]string{}, Nested: map[string]Record{}, Span: span}
	var ds []diag.Diagnostic
	for e := range lit.Fields().IDs() {
		ds = r.field(t, e, spec, ds)
	}
	return r, ds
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

func (r *Record) field(t *syntax.Tree, e syntax.NodeID, spec RecordSpec, ds []diag.Diagnostic) []diag.Diagnostic {
	if t.Kind(e) != syntax.FieldInit {
		return append(ds, diag.Errorf(diag.Location{Span: t.Span(e)}, "manifest records take `field: value` entries only"))
	}
	entry := t.View(e).AsFieldInit()
	name := entry.Name().Text()
	nestedSpec, isNested := spec.Nested[name]
	isList := slices.Contains(spec.Lists, name)
	if !slices.Contains(spec.Fields, name) && !isList && !isNested {
		d := diag.Errorf(diag.Location{Span: t.Span(e)}, fmt.Sprintf("%s has no field %s", r.Kind, name))
		if r.Kind == "Module" && name == "kigumi" {
			d = d.WithHelp(`move kigumi into a Toolchain record: Toolchain { kigumi: Kigumi { version: ">=0.1" } }`)
		}
		return append(ds, d)
	}
	_, dupString := r.Fields[name]
	_, dupList := r.StringLists[name]
	_, dupNested := r.Nested[name]
	if dupString || dupList || dupNested {
		return append(ds, diag.Errorf(diag.Location{Span: t.Span(e)}, fmt.Sprintf("field %s given twice", name)))
	}
	val := entry.Value().ID()
	if isNested {
		if t.Kind(val) != syntax.RecordLit {
			return append(ds, diag.Errorf(diag.Location{Span: t.Span(val)}, fmt.Sprintf("%s.%s must be a record literal such as `%s { ... }`", r.Kind, name, nestedSpec.Head)))
		}
		lit := t.View(val).AsRecordLit()
		head := lit.Head()
		wantHead := nestedSpec.Head
		if wantHead == "" {
			wantHead = name
		}
		if head.Kind() != syntax.Ident || head.Tok().Text() != wantHead {
			return append(ds, diag.Errorf(diag.Location{Span: t.Span(val)}, fmt.Sprintf("%s.%s must be a `%s { ... }` record", r.Kind, name, wantHead)))
		}
		span := recordSpan(t, val, t.Span(val))
		nested, nds := decodeRecord(t, val, name, nestedSpec, span)
		ds = append(ds, nds...)
		r.Nested[name] = nested
		return ds
	}
	if isList {
		values, ok := plainStringList(t, val)
		if !ok {
			return append(ds, diag.Errorf(diag.Location{Span: t.Span(val)}, fmt.Sprintf("%s must be an array of plain string literals", name)).WithHelp(`write a list such as ["--flag"]`))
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
