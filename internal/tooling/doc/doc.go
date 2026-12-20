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

// Module renders every selected package, keyed by package path.
func Module(m *driver.Module, opts Options) map[string]string {
	out := map[string]string{}
	for _, path := range m.Order {
		p := m.Packages[path]
		if opts.Std {
			if !p.Std {
				continue
			}
		} else if p.Std || p.Module != "" {
			continue
		}
		if text := renderPackage(p, opts, m.Packages); text != "" {
			out[path] = text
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
	return renderPackage(p, opts, nil)
}

// renderPackage also lists what `pub import {A} from path` re-exports, taken from the named package.
func renderPackage(p *driver.Package, opts Options, pkgs map[string]*driver.Package) string {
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
		return ""
	}
	var sb strings.Builder
	sb.WriteString("# " + p.Path + "\n")
	section(&sb, "Types", types, func(e entry) {
		for _, m := range methods[e.name] {
			write(&sb, "#### ", m)
		}
		delete(methods, e.name)
	})
	section(&sb, "Interfaces", ifaces, nil)
	for _, owner := range owners {
		if ms, ok := methods[owner]; ok {
			sb.WriteString("\n## Methods of " + owner + "\n")
			for _, m := range ms {
				write(&sb, "### ", m)
			}
		}
	}
	section(&sb, "Functions", fns, nil)
	section(&sb, "Constants", consts, nil)
	section(&sb, "Statics", statics, nil)
	section(&sb, "Re-exports", reexports, nil)
	return sb.String()
}

func section(sb *strings.Builder, title string, es []entry, after func(entry)) {
	if len(es) == 0 {
		return
	}
	sb.WriteString("\n## " + title + "\n")
	for _, e := range es {
		write(sb, "### ", e)
		if after != nil {
			after(e)
		}
	}
}

func write(sb *strings.Builder, prefix string, e entry) {
	name := e.name
	if e.recv != "" {
		name = e.recv + "." + name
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
