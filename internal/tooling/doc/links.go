package doc

import "strings"

// mdLink is one inline Markdown link found in text.
type mdLink struct {
	label string
	dest  string
	end   int // offset just past the closing ')'
}

// scanLink parses the inline link that starts at text[at] == '['. Labels may
// nest brackets; destinations may contain balanced parentheses and backslash
// escapes, and an angle-bracketed destination ends at its '>'. It reports false
// when the text does not hold a complete link, so the caller can fall back to
// treating the bracket as literal. Both the href builder and the site
// validators go through this parser, so a target is cut at the same place
// everywhere.
func scanLink(text string, at int) (mdLink, bool) {
	if at < 0 || at >= len(text) || text[at] != '[' {
		return mdLink{}, false
	}
	return scanLinkMatched(text, at, matchingBracket(text, at))
}

func scanLinkMatched(text string, at, close int) (mdLink, bool) {
	if close < 0 || close+1 >= len(text) || text[close+1] != '(' {
		return mdLink{}, false
	}
	dest, end, ok := scanDest(text, close+2)
	if !ok {
		return mdLink{}, false
	}
	return mdLink{label: unescapeDest(text[at+1 : close]), dest: dest, end: end}, true
}

// matchingBracket returns the index of the ']' closing the '[' at open, or -1
// when it never closes. Backslash escapes, nested brackets and code spans count
// the way CommonMark reads a link label.
func matchingBracket(text string, open int) int {
	depth := 0
	for i := open; i < len(text); {
		switch text[i] {
		case '\\':
			if i+1 < len(text) {
				i += 2
			} else {
				i++
			}
		case '`':
			if _, _, end, ok := codeSpan(text, i); ok {
				i = end
			} else {
				i += backtickRun(text, i)
			}
		case '[':
			depth++
			i++
		case ']':
			depth--
			if depth == 0 {
				return i
			}
			i++
		default:
			i++
		}
	}
	return -1
}

func backtickRun(text string, at int) int {
	n := 1
	for at+n < len(text) && text[at+n] == '`' {
		n++
	}
	return n
}

// codeSpan returns the content range and the offset past the closing backtick
// run for a code span opening at text[at]. An unmatched run is not a code span.
func codeSpan(text string, at int) (start, close, end int, ok bool) {
	if at < 0 || at >= len(text) || text[at] != '`' {
		return 0, 0, 0, false
	}
	run := backtickRun(text, at)
	start = at + run
	for i := start; i < len(text); {
		if text[i] != '`' {
			i++
			continue
		}
		if next := i + backtickRun(text, i); next-i == run {
			return start, i, next, true
		} else {
			i = next
		}
	}
	return 0, 0, 0, false
}

// bracketMatches pairs each '[' with its closing ']' in one pass, skipping
// escaped bytes and code spans the way the inline renderer reads them.
func bracketMatches(text string) map[int]int {
	matches := make(map[int]int)
	var stack []int
	for i := 0; i < len(text); {
		switch text[i] {
		case '\\':
			if i+1 < len(text) {
				i += 2
			} else {
				i++
			}
		case '`':
			if _, _, end, ok := codeSpan(text, i); ok {
				i = end
			} else {
				i += backtickRun(text, i)
			}
		case '[':
			stack = append(stack, i)
			i++
		case ']':
			if n := len(stack); n > 0 {
				matches[stack[n-1]] = i
				stack = stack[:n-1]
			}
			i++
		default:
			i++
		}
	}
	return matches
}

// scanDest reads the destination of a link whose '(' ends at at, returning it
// plus the offset one past the closing ')'. Parentheses inside the destination
// must balance, as CommonMark allows; a space ends the destination and starts
// an optional title, which is consumed up to the ')'.
func scanDest(text string, at int) (string, int, bool) {
	i := at
	for i < len(text) && (text[i] == ' ' || text[i] == '\t') {
		i++
	}
	if i < len(text) && text[i] == '<' {
		for j := i + 1; j < len(text); j++ {
			switch text[j] {
			case '\\':
				j++
			case '>':
				if k := closingParen(text, j+1); k >= 0 {
					return unescapeDest(text[i+1 : j]), k + 1, true
				}
				return "", 0, false
			}
		}
		return "", 0, false
	}
	depth, start := 0, i
	for ; i < len(text); i++ {
		switch text[i] {
		case '\\':
			i++
		case '(':
			depth++
		case ')':
			if depth == 0 {
				return unescapeDest(text[start:i]), i + 1, true
			}
			depth--
		case ' ', '\t', '\n':
			if k := closingParen(text, i); k >= 0 {
				return unescapeDest(text[start:i]), k + 1, true
			}
			return "", 0, false
		}
	}
	return "", 0, false
}

// closingParen returns the index of the ')' that ends a link once its
// destination is complete, or -1 when the link runs past the line.
func closingParen(text string, at int) int {
	for i := at; i < len(text); i++ {
		switch text[i] {
		case '\\':
			i++
		case ')':
			return i
		case '\n':
			return -1
		}
	}
	return -1
}

// linkTargets returns the destination of every inline link in src in order.
// Fenced code blocks and code spans hold no links.
func linkTargets(src string) []string {
	var out []string
	var inFence bool
	var fenceMark byte
	var fenceWidth int
	for _, line := range markdownLines(src) {
		mark, width, info := fenceLine(line)
		if inFence {
			if mark == fenceMark && width >= fenceWidth && info == "" {
				inFence = false
			}
			continue
		}
		if width > 0 && (mark != '`' || !strings.ContainsRune(info, '`')) {
			inFence, fenceMark, fenceWidth = true, mark, width
			continue
		}
		out = inlineLinkTargets(line, out)
	}
	return out
}

func inlineLinkTargets(text string, out []string) []string {
	matches := bracketMatches(text)
	for i := 0; i < len(text); {
		switch text[i] {
		case '`':
			if _, _, end, ok := codeSpan(text, i); ok {
				i = end
			} else {
				i += backtickRun(text, i)
			}
		case '[':
			if close, ok := matches[i]; ok {
				if l, ok := scanLinkMatched(text, i, close); ok {
					out = append(out, l.dest)
					i = l.end
					continue
				}
			}
			i++
		default:
			i++
		}
	}
	return out
}

// unescapeDest resolves the backslash escapes CommonMark allows in a link
// label or destination, so `\(` reaches the href as `(`.
func unescapeDest(s string) string {
	if !strings.ContainsRune(s, '\\') {
		return s
	}
	var sb strings.Builder
	sb.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) && isASCIIPunct(s[i+1]) {
			i++
		}
		sb.WriteByte(s[i])
	}
	return sb.String()
}

func isASCIIPunct(c byte) bool {
	return c >= '!' && c <= '/' || c >= ':' && c <= '@' || c >= '[' && c <= '`' || c >= '{' && c <= '~'
}
