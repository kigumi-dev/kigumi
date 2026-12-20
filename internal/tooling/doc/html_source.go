package doc

import (
	"html"
	"net/url"
	"strconv"
	"strings"
)

func sourceHref(base, file string, line int) string {
	base = strings.TrimSuffix(base, "/")
	parts := strings.Split(file, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return base + "/" + strings.Join(parts, "/") + "#L" + strconv.Itoa(line)
}

func sourceLinkHTML(base string, ref SourceRef, heading string) string {
	if base == "" || ref.Path == "" || ref.Line <= 0 {
		return ""
	}
	href := sourceHref(base, ref.Path, ref.Line)
	title := ref.Path + ":" + strconv.Itoa(ref.Line)
	return `<a class="source-link" href="` + html.EscapeString(href) +
		`" title="` + html.EscapeString(title) +
		`" aria-label="View source for ` + html.EscapeString(heading) + `">source</a>`
}
