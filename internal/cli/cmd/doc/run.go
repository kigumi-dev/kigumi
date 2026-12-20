package doc

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"kigumi/internal/base/errors"
	"kigumi/internal/cli/exit"
	"kigumi/internal/cli/session"
	"kigumi/internal/toolchain/driver"
	docgen "kigumi/internal/tooling/doc"
)

func run(io session.IO, opts options) error {
	gen := docgen.Options{All: opts.all, Std: opts.target == "std"}
	m, cleanup, err := load(io, opts.session, opts.target, gen.Std)
	if err != nil {
		return err
	}
	defer cleanup()
	res, err := driver.Check(m)
	if err != nil {
		return errors.WrapErr(err, "check documentation source")
	}
	fmt.Fprint(io.Err, res.Render())
	if res.HasErrors() && !opts.allowIncomplete {
		fmt.Fprintln(io.Err, "help: fix the semantic errors, or use --allow-incomplete to render unfinished declarations")
		return exit.Code(1)
	}
	docs := docgen.ModuleDocuments(m, gen)
	pages := make(map[string]string, len(docs))
	for p, d := range docs {
		pages[p] = d.Markdown
	}
	if opts.checkSnippets {
		count, err := docgen.CheckSnippets(m, pages)
		if err != nil {
			return errors.WrapErr(err, "check documentation snippets")
		}
		fmt.Fprintf(io.Err, "checked %d documentation snippets\n", count)
	}
	if opts.html {
		if opts.outDir == "" {
			return &exit.UsageError{Err: errors.NewErrf("--html needs -o <dir>")}
		}
		title := opts.target
		if !gen.Std {
			title = m.Name
		}
		var site map[string]string
		if gen.Std {
			site, err = docgen.HTMLSite(docs, docgen.HTMLSiteOptions{
				Title:        "Standard Library",
				SiteTitle:    "Kigumi",
				SidebarTitle: "Standard Library",
				Mount:        "docs/std",
				StripPrefix:  "std/",
				SourceBase:   "https://github.com/kigumi-dev/kigumi/blob/master/",
				Website:      true,
			})
		} else {
			site, err = docgen.HTML(pages, title)
		}
		if err != nil {
			return errors.WrapErr(err, "render doc site")
		}
		files := make(map[string][]byte, len(site))
		for name, text := range site {
			files[name] = []byte(text)
		}
		if err := docgen.Publish(opts.outDir, files, docgen.ValidateSite); err != nil {
			return errors.WrapErr(err, "publish doc site")
		}
		return nil
	}
	paths := make([]string, 0, len(pages))
	for p := range pages {
		paths = append(paths, p)
	}
	if opts.outDir == "" {
		sort.Strings(paths)
		for _, p := range paths {
			fmt.Fprint(io.Out, pages[p])
			fmt.Fprintln(io.Out)
		}
		return nil
	}
	files := make(map[string][]byte, len(pages)+1)
	for p, text := range pages {
		files[p+".md"] = []byte(text)
	}
	indexName := docgen.IndexFileName(paths, ".md", "README.md")
	files[indexName] = []byte(strings.TrimSpace(docgen.Index(pages)) + "\n")
	if err := docgen.Publish(opts.outDir, files, docgen.ValidateMarkdownSite); err != nil {
		return errors.WrapErr(err, "publish doc pages")
	}
	return nil
}

func load(io session.IO, s session.Session, target string, std bool) (*driver.Module, func(), error) {
	if !std {
		m, err := s.LoadWhole(target, false, io.Err)
		return m, func() {}, err
	}
	stdRoot := s.StdRoot()
	root, err := os.MkdirTemp("", "kigumi-doc-")
	if err != nil {
		return nil, nil, errors.WrapErr(err, "create documentation context")
	}
	cleanup := func() { os.RemoveAll(root) }
	tgt, err := s.Target()
	if err != nil {
		cleanup()
		return nil, nil, &exit.ValueError{Err: err}
	}
	m, err := driver.LoadModule(root, driver.LoadOptions{StdRoot: stdRoot, Target: tgt, Compiler: session.CompilerOptions()})
	if err != nil {
		cleanup()
		return nil, nil, errors.WrapErr(err, "load std")
	}
	if m.ReportDiagnostics(io.Err) {
		cleanup()
		return nil, nil, exit.Code(1)
	}
	return m, cleanup, nil
}
