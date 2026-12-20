package module

import (
	"bytes"
	"sort"
	"strings"

	"kigumi/internal/lang/token"
)

// deletion is one byte range removed from a manifest. fullLine marks a range
// that spans whole lines (including the final newline), so blank-line cleanup
// applies at its join; an inline record deletion removes only that record and
// its separator, leaving unrelated records on the same line intact.
type deletion struct {
	start, end int
	fullLine   bool
}

// dropRecords removes the matching record spans and, when withComments is
// set, the comment lines directly above line-owned records unless a kept
// record follows on the very next line (then the comment heads the group). A
// removal spanning whole lines collapses a blank line it would leave doubled.
func dropRecords(f *token.File, recs []Record, withComments bool, match func(Record) bool) ([]byte, bool) {
	src := f.Src
	keptStartLine := map[int]bool{}
	for _, r := range recs {
		if !match(r) && r.Span.End > r.Span.Start {
			keptStartLine[f.Line(r.Span.Start)] = true
		}
	}
	var dels []deletion
	for _, r := range recs {
		if !match(r) || r.Span.End <= r.Span.Start {
			continue
		}
		startLine := f.Line(r.Span.Start)
		endLine := f.Line(r.Span.End - 1)
		if recordOwnsLines(f, r.Span, startLine, endLine) {
			start := int(f.LineSpan(startLine).Start)
			end := int(f.LineSpan(endLine).End)
			if end < len(src) && src[end] == '\n' {
				end++
			}
			if withComments && !keptStartLine[endLine+1] {
				for l := startLine - 1; l >= 1; l-- {
					if !strings.HasPrefix(strings.TrimSpace(f.LineText(l)), "//") {
						break
					}
					start = int(f.LineSpan(l).Start)
				}
			}
			dels = append(dels, deletion{start: start, end: end, fullLine: true})
			continue
		}
		if d := inlineDeletion(f, r.Span); d.end > d.start {
			dels = append(dels, d)
		}
	}
	if len(dels) == 0 {
		return nil, false
	}
	sort.Slice(dels, func(i, j int) bool {
		if dels[i].start != dels[j].start {
			return dels[i].start < dels[j].start
		}
		return dels[i].end < dels[j].end
	})
	merged := make([]deletion, 0, len(dels))
	for _, d := range dels {
		if len(merged) == 0 || d.start > merged[len(merged)-1].end {
			merged = append(merged, d)
			continue
		}
		last := &merged[len(merged)-1]
		if d.end > last.end {
			last.end = d.end
		}
		last.fullLine = last.fullLine || d.fullLine
	}
	var out bytes.Buffer
	var joins []int
	prev := 0
	for _, d := range merged {
		if d.start > prev {
			out.Write(src[prev:d.start])
		}
		if d.fullLine {
			joins = append(joins, out.Len())
		}
		if d.end > prev {
			prev = d.end
		}
	}
	if prev < len(src) {
		out.Write(src[prev:])
	}
	res := out.Bytes()
	for i := len(joins) - 1; i >= 0; i-- {
		res = collapseBlankAfter(res, joins[i])
	}
	res = append(bytes.TrimRight(res, "\n"), '\n')
	return res, true
}

// recordOwnsLines reports whether the record is the only non-whitespace
// content on its first and last lines, allowing a trailing semicolon on the
// last line.
func recordOwnsLines(f *token.File, span token.Span, startLine, endLine int) bool {
	src := f.Src
	start := int(f.LineSpan(startLine).Start)
	end := int(f.LineSpan(endLine).End)
	if int(span.Start) < start || int(span.End) > end {
		return false
	}
	if strings.TrimSpace(string(src[start:int(span.Start)])) != "" {
		return false
	}
	after := strings.TrimSpace(string(src[int(span.End):end]))
	return after == "" || after == ";"
}

// inlineDeletion removes only a record sharing its line with other content.
// It also removes one adjacent `;` separator and the horizontal whitespace
// beside it so the remaining statement stays syntactically valid.
func inlineDeletion(f *token.File, span token.Span) deletion {
	src := f.Src
	endLine := f.Line(span.End - 1)
	lineEnd := int(f.LineSpan(endLine).End)
	j := int(span.End)
	for j < lineEnd && (src[j] == ' ' || src[j] == '\t') {
		j++
	}
	if j < lineEnd && src[j] == ';' {
		j++
		for j < lineEnd && (src[j] == ' ' || src[j] == '\t') {
			j++
		}
		return deletion{start: int(span.Start), end: j}
	}
	startLine := f.Line(span.Start)
	lineStart := int(f.LineSpan(startLine).Start)
	j = int(span.Start)
	for j > lineStart && (src[j-1] == ' ' || src[j-1] == '\t') {
		j--
	}
	if j > lineStart && src[j-1] == ';' {
		j--
		for j > lineStart && (src[j-1] == ' ' || src[j-1] == '\t') {
			j--
		}
		return deletion{start: j, end: int(span.End)}
	}
	return deletion{start: int(span.Start), end: int(span.End)}
}

// collapseBlankAfter removes blank lines immediately following a full-line
// deletion when the deletion joins them to a blank line or the file start,
// matching the line-based cleanup a removed record would otherwise leave
// doubled.
func collapseBlankAfter(b []byte, p int) []byte {
	if p > len(b) {
		p = len(b)
	}
	prevBlank := p == 0
	if p > 0 && b[p-1] == '\n' {
		start := bytes.LastIndexByte(b[:p-1], '\n') + 1
		prevBlank = len(bytes.TrimSpace(b[start:p-1])) == 0
	}
	if !prevBlank {
		return b
	}
	for p < len(b) {
		nl := bytes.IndexByte(b[p:], '\n')
		lineEnd := len(b)
		if nl >= 0 {
			lineEnd = p + nl
		}
		if len(bytes.TrimSpace(b[p:lineEnd])) != 0 {
			break
		}
		removeEnd := lineEnd
		if nl >= 0 {
			removeEnd++
		}
		b = append(b[:p], b[removeEnd:]...)
	}
	return b
}
