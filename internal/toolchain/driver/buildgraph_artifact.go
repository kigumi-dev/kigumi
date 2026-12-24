package driver

import (
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"kigumi/internal/lang/diag"
	"kigumi/internal/toolchain/buildgraph"
	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/module"
	"kigumi/internal/toolchain/policy"
)

// artifactOut is where an artifact lands: `<out>/<name>` for an executable,
// `<out>/<name>.a` for a library archive.
func artifactOut(outDir string, a *buildgraph.Artifact) string {
	return filepath.Join(outDir, buildgraph.ArtifactOutputNames(a)[0])
}

// buildArtifact loads the module for the artifact's own target with the C sources and links of the artifact and of
// everything it uses, so platform files and a second target's compile fall out of LoadModule, then links it with BuildWith.
type artifactGraphInputs struct {
	order     []int
	sources   []string
	linkFiles []string
	links     []module.Link
}

func collectArtifactGraphInputs(g *buildgraph.Graph, idx int, root string, filePath func(int) string) artifactGraphInputs {
	var in artifactGraphInputs
	seen := map[int]bool{}
	var merge func(int)
	merge = func(id int) {
		if seen[id] {
			return
		}
		seen[id] = true
		in.order = append(in.order, id)
		art := g.Artifacts[id]
		for _, f := range art.ExtraSources {
			in.sources = append(in.sources, filePath(f))
		}
		for _, f := range art.LinkFiles {
			in.linkFiles = append(in.linkFiles, filePath(f))
		}
		for _, l := range art.ExtraLinks {
			if l.Search != "" && !filepath.IsAbs(l.Search) {
				l.Search = filepath.Join(root, filepath.FromSlash(l.Search))
			}
			in.links = append(in.links, module.Link{Library: l.Library, Search: l.Search})
		}
		for _, u := range art.Uses {
			merge(u)
		}
	}
	merge(idx)
	return in
}

func loadArtifactFromGraph(p *BuildProgram, g *buildgraph.Graph, targets []buildconfig.Target, idx int, root string, filePath func(int) string) (*Module, artifactGraphInputs, error) {
	a := g.Artifacts[idx]
	inputs := collectArtifactGraphInputs(g, idx, root, filePath)
	var usedModules []*Module
	for _, id := range inputs.order {
		if id == idx {
			continue
		}
		used, err := loadArtifactModule(p, g.Artifacts[id], targets[id], nativeExtras{})
		if err != nil {
			return nil, inputs, fmt.Errorf("artifact %s uses %s: %w", a.Name, g.Artifacts[id].Name, err)
		}
		usedModules = append(usedModules, used)
	}
	m, err := loadArtifactModule(p, a, targets[idx], nativeExtras{sources: inputs.sources, links: inputs.links, uses: usedModules})
	if err != nil {
		return nil, inputs, fmt.Errorf("artifact %s: %w", a.Name, err)
	}
	return m, inputs, nil
}

func buildArtifact(p *BuildProgram, rg *ResolvedGraph, idx int, filePath func(int) string, outDir string, opts ExecOptions, stderr io.Writer) error {
	g := rg.Graph
	a, t := g.Artifacts[idx], rg.Targets[idx]
	root, _ := p.Module.compiler.Abs(p.Module.Root)
	m, inputs, err := loadArtifactFromGraph(p, g, rg.Targets, idx, root, filePath)
	if err != nil {
		return err
	}
	link, err := artifactLink(rg, idx, opts.Link)
	if err != nil {
		return err
	}
	var built BuildReport
	buildOpts := BuildOptions{Target: t, CFlags: append(append([]string{}, opts.CFlags...), a.CFlags...), LinkFlags: append(append([]string{}, a.LinkFlags...), inputs.linkFiles...), Entry: a.Entry, Reproducible: opts.Reproducible, Env: opts.Env, Link: link, SizeMin: opts.SizeMin, Report: &built, Progress: opts.Progress}
	if a.LinkerScript != nil {
		buildOpts.LinkerScript = filePath(*a.LinkerScript)
	}
	ok, err := BuildWith(m, artifactOut(outDir, a), stderr, buildOpts)
	if err != nil {
		return fmt.Errorf("artifact %s: %w", a.Name, err)
	}
	if !ok {
		return fmt.Errorf("artifact %s did not build", a.Name)
	}
	if opts.Reports != nil {
		opts.Reports[a.Name] = built
	}
	if report := ResourceReport(m.LastAnalysis()); len(report) > 0 {
		if diag.PrettyFor(stderr) {
			fmt.Fprintf(stderr, "%s %s %s %s\n", diag.Cyan("╭─"), diag.IconResource, diag.Bold("artifact "+a.Name), "resources")
			for i, line := range report {
				connector := "├─"
				if i == len(report)-1 {
					connector = "╰─"
				}
				fmt.Fprintf(stderr, "%s %s %s\n", diag.Cyan("│"), diag.Cyan(connector), line)
			}
		} else {
			fmt.Fprintf(stderr, "artifact %s resources:\n", a.Name)
			for _, line := range report {
				fmt.Fprintf(stderr, "  %s\n", line)
			}
		}
	}
	return nil
}

type nativeExtras struct {
	sources []string
	links   []module.Link
	uses    []*Module
}

func loadArtifactModule(p *BuildProgram, a *buildgraph.Artifact, target buildconfig.Target, extras nativeExtras) (*Module, error) {
	lo := p.Module.loadOptions()
	lo.Target = target
	lo.ExtraSources, lo.ExtraLinks, lo.nativeUses = extras.sources, extras.links, extras.uses
	lo.Deny, lo.Ceiling, lo.ArtifactName = a.Deny, a.Ceiling, a.Name
	dir := cleanArtifactDir(a.Dir)
	if a.Kind == "library" && target.EntrylessLibrary() && dir != "" {
		root, err := p.Module.compiler.Abs(p.Module.Root)
		if err != nil {
			return nil, err
		}
		info, err := os.Stat(filepath.Join(root, filepath.FromSlash(dir)))
		if err != nil {
			return nil, fmt.Errorf("artifact %s: directory %q: %w", a.Name, dir, err)
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("artifact %s: %q is not a directory", a.Name, dir)
		}
	}
	lo.RootDirs = []string{dir}
	m, err := LoadModule(p.Module.Root, lo)
	if err != nil {
		return nil, err
	}
	if a.Kind == "library" && target.EntrylessLibrary() {
		entry, found, nested, err := mobileLibraryEntry(m, dir)
		if err != nil {
			return nil, fmt.Errorf("artifact %s: %w", a.Name, err)
		}
		if found {
			m.Entry, m.ExplicitEntry = entry, true
		} else {
			if len(nested) != 0 {
				m.skipPackages = map[string]bool{}
				for _, name := range nested {
					if pkg := packageOfFile(m, name); pkg != "" {
						m.skipPackages[pkg] = true
					}
				}
			}
			if !hasOwnPackageUnder(m, dir) {
				where := dir
				if where == "" {
					where = "."
				}
				return nil, fmt.Errorf("artifact %s: no Kigumi package under %q", a.Name, where)
			}
			m.Entry, m.ExplicitEntry = "", false
		}
	} else {
		entry, err := scriptUnder(m, dir)
		if err != nil {
			return nil, err
		}
		m.Entry, m.ExplicitEntry = entry, true
	}
	report := policy.Evaluate(m.Violations, lo.Policy, LinkIdentityViolations(m, target)...)
	if report.HasErrors() {
		return nil, fmt.Errorf("%s", report.Render())
	}
	return m, nil
}

// graphFilePath resolves a graph file through the same roots at plan and execution time.
func graphFilePath(root, outDir string, g *buildgraph.Graph) func(int) string {
	return func(id int) string {
		f := g.Files[id]
		switch f.Kind {
		case "literal":
			return filepath.Join(root, filepath.FromSlash(f.Path))
		case "artifactOutput":
			return artifactOut(outDir, g.Artifacts[f.Artifact])
		}
		return filepath.Join(outDir, f.Path)
	}
}

// cleanArtifactDir canonicalizes a root-relative artifact directory: "", "."
// and "./" all name the module root, and repeated or leading separators collapse.
func cleanArtifactDir(dir string) string {
	clean := path.Clean(filepath.ToSlash(dir))
	if clean == "." {
		return ""
	}
	return clean
}

// scriptsUnder lists the script-shaped files under dir (root-relative, "" for
// the root itself).
func scriptsUnder(m *Module, dir string) []string {
	dir = cleanArtifactDir(dir)
	var scripts []string
	for _, path := range m.Order {
		p := m.Packages[path]
		rel := m.Rel(path)
		if p.Std || p.Module != "" || m.skipPackages[path] || !(dir == "" || rel == dir || strings.HasPrefix(rel, dir+"/")) {
			continue
		}
		for _, t := range p.Files {
			if t.HasTopLevelStatements() || t.HasExplicitMain() {
				scripts = append(scripts, t.File.Name)
			}
		}
	}
	return scripts
}

// mobileLibraryEntry accepts a script only in the artifact directory's own
// package. Scripts in subdirectories are separate programs and are excluded
// from an entryless library rather than narrowing its exported surface.
func mobileLibraryEntry(m *Module, dir string) (string, bool, []string, error) {
	var direct, nested []string
	for _, name := range scriptsUnder(m, dir) {
		if cleanArtifactDir(path.Dir(filepath.ToSlash(name))) == dir {
			direct = append(direct, name)
		} else {
			nested = append(nested, name)
		}
	}
	switch len(direct) {
	case 0:
		return "", false, nested, nil
	case 1:
		return direct[0], true, nested, nil
	default:
		return "", false, nested, fmt.Errorf("several entry files under %q: %s", dir, strings.Join(direct, ", "))
	}
}

func packageOfFile(m *Module, name string) string {
	for _, path := range m.Order {
		for _, t := range m.Packages[path].Files {
			if t.File.Name == name {
				return path
			}
		}
	}
	return ""
}

func hasOwnPackageUnder(m *Module, dir string) bool {
	for _, path := range m.Order {
		if m.skipPackages[path] {
			continue
		}
		p := m.Packages[path]
		if p.Std || p.Module != "" || p.Header || len(p.Files) == 0 {
			continue
		}
		rel := m.Rel(path)
		if dir == "" || rel == dir || strings.HasPrefix(rel, dir+"/") {
			return true
		}
	}
	return false
}

// scriptUnder names the one script-shaped file in the package tree at dir
// (root-relative, "" for the root itself).
func scriptUnder(m *Module, dir string) (string, error) {
	dir = cleanArtifactDir(dir)
	scripts := scriptsUnder(m, dir)
	var rootMain string
	for _, name := range scripts {
		if filepath.ToSlash(name) == path.Join(dir, "main.kg") {
			rootMain = name
			break
		}
	}
	if rootMain != "" {
		return rootMain, nil
	}
	var mains []string
	for _, name := range scripts {
		if filepath.Base(name) == "main.kg" {
			mains = append(mains, name)
		}
	}
	switch len(mains) {
	case 1:
		return mains[0], nil
	case 0:
	default:
		return "", fmt.Errorf("several entry files under %q: %s", dir, strings.Join(scripts, ", "))
	}
	switch len(scripts) {
	case 1:
		return scripts[0], nil
	case 0:
		return "", fmt.Errorf("no entry file under %q", dir)
	}
	return "", fmt.Errorf("several entry files under %q: %s", dir, strings.Join(scripts, ", "))
}
