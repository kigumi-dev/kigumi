package doc

import (
	"html"
	"strconv"
	"strings"
)

// markdownPage converts the subset of Markdown the renderer emits into HTML,
// resolving hrefs relative to selfDir and uniquing heading ids. pages is the set
// of pages the site publishes; a relative link outside it renders as text. It
// also returns the second- and third-level headings for the on-page table of
// contents.
func markdownPage(md string, links linkContext, sources []SourceRef, sourceBase string) (string, []tocEntry) {
	var sb strings.Builder
	lines := markdownLines(md)
	inCode, inList, inPara := false, false, false
	var codeLang string
	var codeMark byte
	var codeWidth, codeIndent int
	var codeLines []string
	var toc []tocEntry
	srcIndex := 0
	seen := map[string]int{"kg-content": 1}
	closePara := func() {
		if inPara {
			sb.WriteString("</p>\n")
			inPara = false
		}
	}
	closeList := func() {
		if inList {
			sb.WriteString("</ul>\n")
			inList = false
		}
	}
	flushCode := func() {
		writeCodeBody(&sb, codeLang, strings.Join(codeLines, "\n"))
		sb.WriteString("</code></pre>\n</div>\n")
		codeLines = nil
	}
	for _, line := range lines {
		mark, width, info := fenceLine(line)
		switch {
		case inCode && mark == codeMark && width >= codeWidth && info == "":
			flushCode()
			inCode = false
		case inCode:
			codeLines = append(codeLines, stripFenceIndent(line, codeIndent))
		case width > 0 && (mark != '`' || !strings.ContainsRune(info, '`')):
			closePara()
			closeList()
			codeLang, codeMark, codeWidth = info, mark, width
			codeIndent = leadingSpaces(line)
			sb.WriteString(`<div class="code-block" data-lang="` + html.EscapeString(codeLang) + `"><pre><code` + langClass(codeLang) + `>`)
			inCode = true
		case strings.HasPrefix(line, "#"):
			closePara()
			closeList()
			level := len(line) - len(strings.TrimLeft(line, "#"))
			text := strings.TrimSpace(line[level:])
			base := anchor(text)
			if base == "" {
				base = "section"
			}
			id := uniqueAnchor(seen, base)
			plain := plainInline(text)
			if level >= 2 && level <= 3 {
				toc = append(toc, tocEntry{ID: id, Text: plain, Level: level})
			}
			var source *SourceRef
			if srcIndex < len(sources) {
				candidate := sources[srcIndex]
				if candidate.Level == level && candidate.Heading == plain {
					source = &candidate
					srcIndex++
				}
			}
			tag := "h" + strconv.Itoa(level)
			sb.WriteString("<" + tag + " id=\"" + html.EscapeString(id) + "\">")
			if level >= 2 && level <= 4 {
				sb.WriteString(`<a class="heading-anchor" ` + string(fragmentHref(id)) + ` aria-label="Permalink: ` + html.EscapeString(plain) + `" tabindex="-1">#</a>`)
			}
			sb.WriteString(inline(text, links))
			if source != nil {
				sb.WriteString(sourceLinkHTML(sourceBase, *source, plain))
			}
			sb.WriteString("</" + tag + ">\n")
		case strings.HasPrefix(line, "- "):
			closePara()
			if !inList {
				sb.WriteString("<ul>\n")
				inList = true
			}
			sb.WriteString("<li>" + inline(strings.TrimPrefix(line, "- "), links) + "</li>\n")
		case strings.TrimSpace(line) == "":
			closePara()
			closeList()
		default:
			closeList()
			if !inPara {
				sb.WriteString("<p>")
				inPara = true
			} else {
				sb.WriteString(" ")
			}
			sb.WriteString(inline(line, links))
		}
	}
	closePara()
	closeList()
	if inCode {
		flushCode()
	}
	return sb.String(), toc
}

func langClass(lang string) string {
	words := strings.Fields(lang)
	if len(words) == 0 {
		return ""
	}
	return " class=\"language-" + html.EscapeString(words[0]) + "\""
}

func writeCodeBody(sb *strings.Builder, lang, body string) {
	if body != "" {
		body += "\n"
	}
	words := strings.Fields(lang)
	if len(words) > 0 && words[0] == "kigumi" {
		sb.WriteString(highlightKigumi(body))
	} else {
		sb.WriteString(html.EscapeString(body))
	}
}
