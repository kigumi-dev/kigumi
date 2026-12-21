package doc

import (
	"strconv"
	"strings"
	"unicode"
)

// plainInline strips the inline forms that would be wrong inside a TOC link or
// an aria-label: `code` keeps its text, [label](target) keeps the label.
func plainInline(text string) string {
	matches := bracketMatches(text)
	var sb strings.Builder
	for i := 0; i < len(text); {
		switch text[i] {
		case '`':
			if start, close, end, ok := codeSpan(text, i); ok {
				sb.WriteString(text[start:close])
				i = end
			} else {
				run := backtickRun(text, i)
				sb.WriteString(text[i : i+run])
				i += run
			}
		case '[':
			if close, ok := matches[i]; ok {
				if l, ok := scanLinkMatched(text, i, close); ok {
					sb.WriteString(l.label)
					i = l.end
					continue
				}
			}
			sb.WriteString(text[i : i+1])
			i++
		default:
			j := i + 1
			for j < len(text) && text[j] != '`' && text[j] != '[' {
				j++
			}
			sb.WriteString(text[i:j])
			i = j
		}
	}
	return sb.String()
}

// uniqueAnchor dedups a base id like GitHub's renderer ("-2", "-3", ...) and skips ids already
// taken; seen holds both the bases and the ids handed out.
func uniqueAnchor(seen map[string]int, base string) string {
	n := seen[base]
	id := base
	if n > 0 {
		id = base + "-" + strconv.Itoa(n+1)
		for seen[id] > 0 {
			n++
			id = base + "-" + strconv.Itoa(n+1)
		}
	}
	seen[base] = n + 1
	if id != base {
		seen[id]++
	}
	return id
}

func anchor(text string) string {
	var sb strings.Builder
	for _, r := range strings.ToLower(text) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) || r == '.' || r == '_' || r == '-':
			sb.WriteRune(r)
		case r == ' ':
			sb.WriteByte('-')
		}
	}
	return sb.String()
}
