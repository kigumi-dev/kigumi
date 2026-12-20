package doc

import (
	"fmt"
	"html/template"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// HTMLSiteOptions controls a rendered static site. Mount is the output path
// prefix, and StripPrefix is the package-key prefix removed under it. Website
// also emits the site home and documentation hub.
type HTMLSiteOptions struct {
	Title        string
	SiteTitle    string
	SidebarTitle string
	Mount        string
	StripPrefix  string
	SourceBase   string
	Website      bool
}

// HTML renders the Markdown pages as a static site at the output root.
func HTML(pages map[string]string, title string) (map[string]string, error) {
	docs := make(map[string]Document, len(pages))
	for p, md := range pages {
		docs[p] = Document{Markdown: md}
	}
	return HTMLSite(docs, HTMLSiteOptions{Title: title})
}

// HTMLSite renders package documentation, optionally mounted below a URL path
// and accompanied by the website entry pages.
func HTMLSite(docs map[string]Document, opts HTMLSiteOptions) (map[string]string, error) {
	renderer, err := newSiteRenderer()
	if err != nil {
		return nil, err
	}
	if opts.SiteTitle == "" {
		opts.SiteTitle = opts.Title
	}
	if opts.SidebarTitle == "" {
		opts.SidebarTitle = "Packages"
	}
	keys := make([]string, 0, len(docs))
	for p := range docs {
		keys = append(keys, p)
	}
	sort.Strings(keys)

	relKeys := make([]string, len(keys))
	for i, p := range keys {
		relKeys[i] = strings.TrimPrefix(p, opts.StripPrefix)
	}
	indexName := IndexFileName(relKeys, ".html", "index.html")
	indexOut := indexName
	if opts.Mount != "" {
		indexOut = path.Join(opts.Mount, indexName)
	}
	outPaths := make(map[string]string, len(keys)+1)
	for i, p := range keys {
		out := relKeys[i] + ".html"
		if opts.Mount != "" {
			out = path.Join(opts.Mount, out)
		}
		outPaths[p] = out
	}
	published := make(map[string]bool, len(keys)+1)
	for _, p := range keys {
		published[p] = true
	}
	indexKey := strings.TrimSuffix(indexName, ".html")
	if !published[indexKey] {
		published[indexKey] = true
		outPaths[indexKey] = indexOut
	}

	out := make(map[string]string, len(keys)+3)
	for _, p := range keys {
		outPath := outPaths[p]
		selfOutDir := path.Dir(outPath)
		body, toc := markdownPage(docs[p].Markdown, linkContext{
			selfDir:    pageDir(p),
			selfOutDir: selfOutDir,
			pages:      published,
			out:        outPaths,
		}, docs[p].Sources, opts.SourceBase)
		html, err := renderer.render(renderer.page, pageData{
			Title:        pageTitle(p, opts),
			SiteTitle:    opts.SiteTitle,
			IndexHref:    relHref(selfOutDir, indexOut),
			DocsHref:     docsHref(opts, selfOutDir),
			HomeHref:     homeHref(opts, selfOutDir, indexOut),
			Current:      p,
			SidebarTitle: opts.SidebarTitle,
			IndexLabel:   indexLabel(opts),
			NavTree:      navTreeView(keys, outPaths, selfOutDir, p),
			TOC:          toc,
			Body:         template.HTML(body),
			CSS:          renderer.css,
			JS:           renderer.js,
			ThemeInit:    renderer.themeInit,
		})
		if err != nil {
			return nil, err
		}
		out[outPath] = html
	}

	indexDir := path.Dir(indexOut)
	indexNav := navTreeView(keys, outPaths, indexDir, "")
	indexHTML, err := renderer.render(renderer.index, pageData{
		Title:        titleWithSite(opts.Title, opts.SiteTitle),
		SiteTitle:    opts.SiteTitle,
		IndexHref:    relHref(indexDir, indexOut),
		DocsHref:     docsHref(opts, indexDir),
		HomeHref:     homeHref(opts, indexDir, indexOut),
		SidebarTitle: opts.SidebarTitle,
		IndexLabel:   indexLabel(opts),
		IndexHeading: opts.Title,
		NavTree:      indexNav,
		CSS:          renderer.css,
		JS:           renderer.js,
		ThemeInit:    renderer.themeInit,
		PackageCount: len(keys),
		IndexTree:    indexTreeView(indexNav),
	})
	if err != nil {
		return nil, err
	}
	out[indexOut] = indexHTML

	if opts.Website {
		if err := addWebsite(out, renderer, opts, len(keys), indexOut); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func pageTitle(pkg string, opts HTMLSiteOptions) string {
	title := pkg + " - " + opts.Title
	if opts.Website {
		title = titleWithSite(title, opts.SiteTitle)
	}
	return title
}

func titleWithSite(title, site string) string {
	if title == "" {
		return site
	}
	if site == "" || site == title {
		return title
	}
	return title + " - " + site
}

func docsHref(opts HTMLSiteOptions, selfOutDir string) string {
	if !opts.Website {
		return ""
	}
	return relHref(selfOutDir, "docs/index.html")
}

func homeHref(opts HTMLSiteOptions, selfOutDir, indexOut string) string {
	if !opts.Website {
		return relHref(selfOutDir, indexOut)
	}
	return relHref(selfOutDir, "index.html")
}

func indexLabel(opts HTMLSiteOptions) string {
	if opts.Website {
		return "Standard Library"
	}
	return "All packages"
}

func addWebsite(out map[string]string, renderer *siteRenderer, opts HTMLSiteOptions, packages int, indexOut string) error {
	home, err := renderer.render(renderer.home, frontData{
		Title:     opts.SiteTitle,
		SiteTitle: opts.SiteTitle,
		HomeHref:  "index.html",
		DocsHref:  relHref("", "docs/index.html"),
		Current:   "home",
		CSS:       renderer.css,
		JS:        renderer.js,
		ThemeInit: renderer.themeInit,
	})
	if err != nil {
		return err
	}
	out["index.html"] = home
	docs, err := renderer.render(renderer.docs, frontData{
		Title:     titleWithSite("Documentation", opts.SiteTitle),
		SiteTitle: opts.SiteTitle,
		HomeHref:  relHref("docs", "index.html"),
		DocsHref:  relHref("docs", "docs/index.html"),
		Current:   "docs",
		Sections: []frontSectionView{{
			Name:        opts.Title,
			Meta:        fmt.Sprintf("%d packages", packages),
			Description: "Reference generated from public declarations and doc comments.",
			Href:        relHref("docs", indexOut),
		}},
		CSS:       renderer.css,
		JS:        renderer.js,
		ThemeInit: renderer.themeInit,
	})
	if err != nil {
		return err
	}
	out["docs/index.html"] = docs
	return nil
}

// pageDir is the canonical package directory a page lives in; "" at the root.
func pageDir(p string) string {
	if d := path.Dir(p); d != "." {
		return d
	}
	return ""
}

// relHref returns target as a path relative to the directory fromDir.
func relHref(fromDir, target string) string {
	fromDir = path.Clean(fromDir)
	target = path.Clean(target)
	if fromDir == "." {
		return target
	}
	rel, err := filepath.Rel(filepath.FromSlash(fromDir), filepath.FromSlash(target))
	if err != nil {
		return target
	}
	return filepath.ToSlash(rel)
}
