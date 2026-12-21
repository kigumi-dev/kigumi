package doc

import (
	"html"
	"path"
	"strings"
)

// linkContext resolves Markdown links from one package page to the pages the
// site publishes, using canonical package paths and their output paths.
type linkContext struct {
	selfDir    string
	selfOutDir string
	pages      map[string]bool
	out        map[string]string
}

// inline turns `code` spans and [text](href) links in text into HTML.
func inline(text string, links linkContext) string {
	matches := bracketMatches(text)
	var sb strings.Builder
	for i := 0; i < len(text); {
		switch text[i] {
		case '`':
			if start, close, end, ok := codeSpan(text, i); ok {
				sb.WriteString("<code>" + html.EscapeString(text[start:close]) + "</code>")
				i = end
			} else {
				run := backtickRun(text, i)
				sb.WriteString(html.EscapeString(text[i : i+run]))
				i += run
			}
		case '[':
			if close, ok := matches[i]; ok {
				if l, ok := scanLinkMatched(text, i, close); ok {
					if href, ok := resolveHref(l.dest, links); ok {
						sb.WriteString("<a href=\"" + html.EscapeString(href) + "\">" + html.EscapeString(l.label) + "</a>")
					} else {
						sb.WriteString(html.EscapeString(l.label))
					}
					i = l.end
					continue
				}
			}
			sb.WriteString(html.EscapeString(text[i : i+1]))
			i++
		default:
			j := i + 1
			for j < len(text) && text[j] != '`' && text[j] != '[' {
				j++
			}
			sb.WriteString(html.EscapeString(text[i:j]))
			i = j
		}
	}
	return sb.String()
}

// resolveHref classifies a Markdown link target into a usable href, or reports
// it unusable: only http, https and mailto stay clickable, so a doc comment
// can't carry a javascript: URL, and a relative target is clickable only when
// pages holds the page it names.
func resolveHref(target string, links linkContext) (string, bool) {
	if target == "" {
		return "", false
	}
	if target[0] == '#' {
		return target, true
	}
	if scheme, ok := uriScheme(target); ok {
		switch scheme {
		case "http", "https", "mailto":
			return target, true
		default:
			return "", false
		}
	}
	p, frag := target, ""
	if i := strings.IndexByte(target, '#'); i >= 0 {
		p, frag = target[:i], target[i:]
	}
	page, ok := linkPage(p)
	if !ok {
		return "", false
	}
	site, ok := publishedTarget(page, links.selfDir, links.pages)
	if !ok {
		return "", false
	}
	out, ok := links.out[site]
	if !ok {
		return "", false
	}
	return relHref(links.selfOutDir, out) + frag, true
}

// publishedTarget maps the page path a link names to the page the site serves:
// a target is read relative to selfDir first, matching RFC 3986 resolution,
// then as a canonical package path from the output root.
func publishedTarget(page, selfDir string, pages map[string]bool) (string, bool) {
	if selfDir != "" {
		if sibling := path.Join(selfDir, page); pages[sibling] {
			return sibling, true
		}
	}
	if pages[page] {
		return page, true
	}
	return "", false
}

// linkPage maps a relative Markdown link to the page path it names; the site
// publishes one ".html" page per page path.
func linkPage(p string) (string, bool) {
	switch {
	case strings.HasSuffix(p, ".md"):
		return strings.TrimSuffix(p, ".md"), true
	case strings.HasSuffix(p, ".html"):
		return strings.TrimSuffix(p, ".html"), true
	}
	return "", false
}

// uriScheme reports the lowercase scheme of an absolute URI per RFC 3986, or
// false when target has no scheme.
func uriScheme(target string) (string, bool) {
	for i := 0; i < len(target); i++ {
		c := target[i]
		switch {
		case c == ':':
			if i == 0 {
				return "", false
			}
			return strings.ToLower(target[:i]), true
		case c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z':
		case i > 0 && (c >= '0' && c <= '9' || c == '+' || c == '-' || c == '.'):
		default:
			return "", false
		}
	}
	return "", false
}
