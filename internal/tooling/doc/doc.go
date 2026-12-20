// Package doc renders the declarations of a module as Markdown: one
// document per package, each declaration shown as written with its `///`
// comment, methods grouped under their receiver type.
package doc

import (
	"sort"
	"strconv"
	"strings"

	"kigumi/internal/compiler/syntax"
	"kigumi/internal/toolchain/driver"
)

type Options struct {
	// All includes declarations without `pub`.
	All bool
	// Std selects the std packages instead of the module's own.
	Std bool
}

// SourceRef locates a rendered declaration heading in its source file.
type SourceRef struct {
	Level   int
	Heading string
	Path    string
	Line    int
}

// Document is one rendered package page and the source locations of its
// declaration headings, in heading order.
type Document struct {
	Markdown string
	Sources  []SourceRef
}

// Module renders every selected package, keyed by package path.
func Module(m *driver.Module, opts Options) map[string]string {
	docs := ModuleDocuments(m, opts)
	out := make(map[string]string, len(docs))
	for path, d := range docs {
		out[path] = d.Markdown
	}
	return out
}

// ModuleDocuments is Module with the source location of every declaration.
func ModuleDocuments(m *driver.Module, opts Options) map[string]Document {
	out := map[string]Document{}
	for _, path := range m.Order {
		p := m.Packages[path]
		if opts.Std {
			if !p.Std {
				continue
			}
		} else if p.Std || p.Module != "" {
			continue
		}
		if text, sources := renderPackage(p, opts, m.Packages); text != "" {
			out[path] = Document{Markdown: text, Sources: sources}
		}
	}
	return out
}

// IndexFileName picks the site-relative filename for the generated package-list page, renaming it if a package already uses def.
func IndexFileName(paths []string, ext, def string) string {
	used := make(map[string]bool, len(paths))
	for _, p := range paths {
		used[p+ext] = true
	}
	if !used[def] {
		return def
	}
	base := strings.TrimSuffix(def, ext)
	for i := 2; ; i++ {
		name := base + "-" + strconv.Itoa(i) + ext
		if !used[name] {
			return name
		}
	}
}

// Index lists the rendered packages.
func Index(pages map[string]string) string {
	paths := make([]string, 0, len(pages))
	for p := range pages {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	var sb strings.Builder
	sb.WriteString("# Packages\n\n")
	for _, p := range paths {
		sb.WriteString("- [" + p + "](" + p + ".md)\n")
	}
	return sb.String()
}

// Package renders one package; "" when it has nothing to show.
func Package(p *driver.Package, opts Options) string {
	text, _ := renderPackage(p, opts, nil)
	return text
}

// renderPackage also lists what `pub import {A} from path` re-exports, taken from the named package.
func renderPackage(p *driver.Package, opts Options, pkgs map[string]*driver.Package) (string, []SourceRef) {
	var types, ifaces, fns, consts, statics, reexports []entry
	methods := map[string][]entry{}
	var owners []string
	for _, t := range p.Files {
		if strings.HasSuffix(t.File.Name, "_test.kg") {
			continue
		}
		for d := range t.List(t.Root).IDs() {
			for _, e := range declEntries(t, d, opts.All) {
				switch {
				case e.scoped && p.Std && !opts.All:
				case e.kind == syntax.FnDecl && e.recv != "":
					if _, seen := methods[e.recv]; !seen {
						owners = append(owners, e.recv)
					}
					methods[e.recv] = append(methods[e.recv], e)
				case e.kind == syntax.FnDecl:
					fns = append(fns, e)
				case e.kind == syntax.TypeDecl:
					types = append(types, e)
				case e.kind == syntax.InterfaceDecl:
					ifaces = append(ifaces, e)
				case e.kind == syntax.ConstDecl:
					consts = append(consts, e)
				case e.kind == syntax.StaticDecl:
					statics = append(statics, e)
				case e.kind == syntax.ImportDecl:
					reexports = append(reexports, e)
				}
			}
			for _, e := range reexportedEntries(t, d, pkgs, opts) {
				switch {
				case e.kind == syntax.FnDecl && e.recv != "":
					if _, seen := methods[e.recv]; !seen {
						owners = append(owners, e.recv)
					}
					methods[e.recv] = append(methods[e.recv], e)
				case e.kind == syntax.FnDecl:
					fns = append(fns, e)
				case e.kind == syntax.TypeDecl:
					types = append(types, e)
				case e.kind == syntax.InterfaceDecl:
					ifaces = append(ifaces, e)
				case e.kind == syntax.ConstDecl:
					consts = append(consts, e)
				case e.kind == syntax.StaticDecl:
					statics = append(statics, e)
				}
			}
		}
	}
	if len(types)+len(ifaces)+len(fns)+len(consts)+len(statics)+len(reexports)+len(methods) == 0 {
		return "", nil
	}
	var sb strings.Builder
	var sources []SourceRef
	sb.WriteString("# " + p.Path + "\n")
	section(&sb, "Types", types, &sources, func(e entry) {
		for _, m := range methods[e.name] {
			write(&sb, "#### ", m, &sources)
		}
		delete(methods, e.name)
	})
	section(&sb, "Interfaces", ifaces, &sources, nil)
	for _, owner := range owners {
		if ms, ok := methods[owner]; ok {
			sb.WriteString("\n## Methods of " + owner + "\n")
			for _, m := range ms {
				write(&sb, "### ", m, &sources)
			}
		}
	}
	section(&sb, "Functions", fns, &sources, nil)
	section(&sb, "Constants", consts, &sources, nil)
	section(&sb, "Statics", statics, &sources, nil)
	section(&sb, "Re-exports", reexports, &sources, nil)
	return sb.String(), sources
}

func section(sb *strings.Builder, title string, es []entry, sources *[]SourceRef, after func(entry)) {
	if len(es) == 0 {
		return
	}
	sb.WriteString("\n## " + title + "\n")
	for _, e := range es {
		write(sb, "### ", e, sources)
		if after != nil {
			after(e)
		}
	}
}

func write(sb *strings.Builder, prefix string, e entry, sources *[]SourceRef) {
	name := e.name
	if e.recv != "" {
		name = e.recv + "." + name
	}
	if e.source.path != "" && e.source.line > 0 {
		*sources = append(*sources, SourceRef{Level: strings.Count(prefix, "#"), Heading: name, Path: e.source.path, Line: e.source.line})
	}
	sb.WriteString("\n" + prefix + name + "\n\n```kigumi\n" + e.head + "\n```\n")
	if e.doc != "" {
		sb.WriteString("\n" + e.doc + "\n")
	}
}

// reexportedEntries lists what a `pub import {A, B} from path` node re-exports, methods included.
func reexportedEntries(t *syntax.Tree, d syntax.NodeID, pkgs map[string]*driver.Package, opts Options) []entry {
	if pkgs == nil || t.Kind(d) != syntax.ImportDecl {
		return nil
	}
	imp := t.View(d).AsImportDecl()
	if !imp.Vis().Valid() || t.Kind(imp.Binding().ID()) != syntax.List {
		return nil
	}
	target := pkgs[imp.Path().Join("/")]
	if target == nil {
		return nil
	}
	want := map[string]string{}
	for n := range t.List(imp.Binding().ID()).IDs() {
		switch t.Kind(n) {
		case syntax.Ident:
			name := t.View(n).AsIdent().Name().Text()
			want[name] = name
		case syntax.ImportAlias:
			ia := t.View(n).AsImportAlias()
			want[ia.Name().Name().Text()] = ia.Alias().Name().Text()
		}
	}
	var out []entry
	for _, tt := range target.Files {
		if strings.HasSuffix(tt.File.Name, "_test.kg") {
			continue
		}
		for td := range tt.List(tt.Root).IDs() {
			for _, e := range declEntries(tt, td, opts.All) {
				if e.scoped && target.Std && !opts.All {
					continue
				}
				owner := e.name
				if e.recv != "" {
					owner = e.recv
				}
				exported, ok := want[owner]
				if e.kind == syntax.ImportDecl || !ok {
					continue
				}
				if e.recv != "" {
					e.recv = exported
				} else {
					e.name = exported
				}
				out = append(out, e)
			}
		}
	}
	return out
}
