package doc

import (
	"html"
	"html/template"
	"strings"
)

type indexItemView struct {
	Name     string
	Path     string
	Href     string
	Search   string
	ShowPath bool
}

type indexNodeView struct {
	Label    string
	Path     string
	Count    int
	Branch   bool
	Cards    []indexItemView
	Branches []indexNodeView
}

func indexTreeView(items []navItemView) []indexNodeView {
	out := make([]indexNodeView, 0, len(items))
	for _, item := range items {
		out = append(out, indexBranchView(item))
	}
	return out
}

func indexBranchView(n navItemView) indexNodeView {
	v := indexNodeView{
		Label:  n.Label,
		Path:   n.Path,
		Count:  n.Count,
		Branch: n.Href == "" || len(n.Children) > 0,
	}
	if n.Href != "" {
		v.Cards = append(v.Cards, indexCard(n))
	}
	for _, child := range n.Children {
		if len(child.Children) > 0 {
			v.Branches = append(v.Branches, indexBranchView(child))
		} else {
			v.Cards = append(v.Cards, indexCard(child))
		}
	}
	return v
}

func indexCard(n navItemView) indexItemView {
	name := strings.TrimSuffix(n.Label, "/")
	return indexItemView{
		Name:     name,
		Path:     n.Path,
		Href:     n.Href,
		Search:   n.Search,
		ShowPath: name != n.Path,
	}
}

type tocEntry struct {
	ID    string
	Text  string
	Level int
}

// Href is the whole attribute: html/template would percent-encode a non-ASCII id in a URL context, but the heading carries it raw.
func (e tocEntry) Href() template.HTMLAttr { return fragmentHref(e.ID) }

func fragmentHref(id string) template.HTMLAttr {
	return template.HTMLAttr(`href="#` + html.EscapeString(id) + `"`)
}

type pageData struct {
	Title     string
	SiteTitle string
	IndexHref string
	DocsHref  string
	HomeHref  string
	Current   string

	SidebarTitle string
	IndexLabel   string
	IndexHeading string
	NavTree      []navItemView

	TOC  []tocEntry
	Body template.HTML

	CSS       template.CSS
	JS        template.JS
	ThemeInit template.JS

	PackageCount int
	IndexTree    []indexNodeView
}

type frontSectionView struct {
	Name        string
	Meta        string
	Description string
	Href        string
}

type frontData struct {
	Title     string
	SiteTitle string
	HomeHref  string
	DocsHref  string
	Current   string
	Sections  []frontSectionView
	CSS       template.CSS
	JS        template.JS
	ThemeInit template.JS
}
