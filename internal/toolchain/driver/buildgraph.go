package driver

import (
	"fmt"
	"strings"

	"kigumi/internal/toolchain/buildgraph"
	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/module"
)

// ResolvedGraph is a build graph with targets parsed, frameworks and
// tools matched against descriptors, and an execution order.
type ResolvedGraph struct {
	Graph      *buildgraph.Graph
	Targets    []buildconfig.Target
	Frameworks []FrameworkDescriptor
	// Order interleaves artifacts ("a<i>") and tool steps ("t<j>").
	Order   []string
	options buildconfig.CompilerOptions
}

// ResolveGraph validates a graph before anything runs: every target parses, every framework/tool is registered, and the edges form a DAG.
func ResolveGraph(o buildconfig.CompilerOptions, g *buildgraph.Graph, descriptors []FrameworkDescriptor) (*ResolvedGraph, error) {
	rg := &ResolvedGraph{Graph: g, options: o}
	host := o.HostOrAmbient()
	for _, a := range g.Artifacts {
		t, err := buildconfig.ParseTarget(o, a.Target.Triple, a.Target.Sys)
		if err != nil {
			return nil, fmt.Errorf("artifact %s: %w", a.Name, err)
		}
		switch a.Target.Allocator {
		case "", "none":
			t.Allocator = a.Target.Allocator
		default:
			return nil, fmt.Errorf("artifact %s: allocator %q: want \"\" or \"none\"", a.Name, a.Target.Allocator)
		}
		t.Profile = a.Target.Profile
		t.BlockingExecutor = a.Target.BlockingExecutor
		t.StrictStack = a.Target.StrictStack
		t.StackBudgetKiB = a.Target.StackBudgetKiB
		if a.Kind == "library" && !(t.Archive() || t.MobileHosted()) {
			return nil, fmt.Errorf("artifact %s: host-target library archives need a freestanding, --sys none or mobile target", a.Name)
		}
		if a.Kind == "executable" && t.MobileHosted() {
			return nil, fmt.Errorf("artifact %s: mobile target %s builds a library archive; use Builder.library", a.Name, t.Name())
		}
		if (a.LinkerScript != nil || len(a.LinkFlags) != 0 || len(a.LinkFiles) != 0 || a.Entry != "") && (t.Archive() || t.MobileHosted()) {
			return nil, fmt.Errorf("artifact %s: a linker script, link inputs, link flags and entry symbol need a hosted target", a.Name)
		}
		rg.Targets = append(rg.Targets, t)
	}
	for _, f := range g.Files {
		switch f.Kind {
		case "artifactOutput":
			if f.Artifact < 0 || f.Artifact >= len(g.Artifacts) {
				return nil, fmt.Errorf("file %s references artifact %d, which does not exist", f.Path, f.Artifact)
			}
		case "toolOutput":
			if f.ProducedBy < 0 || f.ProducedBy >= len(g.ToolSteps) {
				return nil, fmt.Errorf("file %s is produced by tool step %d, which does not exist", f.Path, f.ProducedBy)
			}
		}
	}
	for _, a := range g.Artifacts {
		for _, u := range a.Uses {
			if u < 0 || u >= len(g.Artifacts) {
				return nil, fmt.Errorf("artifact %s uses artifact %d, which does not exist", a.Name, u)
			}
		}
		for _, f := range append(append([]int{}, a.ExtraSources...), a.LinkFiles...) {
			if f < 0 || f >= len(g.Files) {
				return nil, fmt.Errorf("artifact %s references input %d, which does not exist", a.Name, f)
			}
		}
		if a.LinkerScript != nil && (*a.LinkerScript < 0 || *a.LinkerScript >= len(g.Files)) {
			return nil, fmt.Errorf("artifact %s references linker script input %d, which does not exist", a.Name, *a.LinkerScript)
		}
	}
	for _, f := range g.Frameworks {
		if f.Name == builtinToolchainName && f.Version == "" {
			rg.Frameworks = append(rg.Frameworks, toolchainDescriptor(o, zigCacheDir(g)))
			continue
		}
		var matches []FrameworkDescriptor
		for _, d := range descriptors {
			if d.Name == f.Name && d.Version == f.Version {
				matches = append(matches, d)
			}
		}
		switch len(matches) {
		case 0:
			return nil, fmt.Errorf("framework %s %s has no descriptor (%s) in the module or its dependencies", f.Name, f.Version, module.FrameworkFileName)
		case 1:
			rg.Frameworks = append(rg.Frameworks, matches[0])
		default:
			dirs := make([]string, len(matches))
			for i, d := range matches {
				dirs[i] = d.Dir
			}
			return nil, fmt.Errorf("framework %s %s is provided by %d descriptors, which one wins would depend on dependency order: %s", f.Name, f.Version, len(matches), strings.Join(dirs, ", "))
		}
	}
	for _, s := range g.ToolSteps {
		for _, f := range s.Inputs {
			if f < 0 || f >= len(g.Files) {
				return nil, fmt.Errorf("tool step %d references input %d, which does not exist", s.ID, f)
			}
		}
		for _, f := range s.Outputs {
			if f < 0 || f >= len(g.Files) {
				return nil, fmt.Errorf("tool step %d references output %d, which does not exist", s.ID, f)
			}
		}
		for _, sec := range s.Secrets {
			if sec < 0 || sec >= len(g.Secrets) {
				return nil, fmt.Errorf("tool step %d references secret %d, which does not exist", s.ID, sec)
			}
		}
		if s.Kind == "artifact" {
			if s.Artifact < 0 || s.Artifact >= len(g.Artifacts) {
				return nil, fmt.Errorf("runArtifact: artifact %d does not exist", s.Artifact)
			}
			art, t := g.Artifacts[s.Artifact], rg.Targets[s.Artifact]
			if errs := validateToolEnvNames(s.EnvNames); len(errs) != 0 {
				return nil, fmt.Errorf("runArtifact %s: %w; list each non-reserved variable once, for example Array.of(\"PKG_CONFIG_PATH\")", art.Name, errs[0])
			}
			if art.Kind != "executable" {
				return nil, fmt.Errorf("runArtifact %s: not an executable artifact (recorded by %s)", art.Name, s.Provenance.Package)
			}
			if t.Archive() || t.OS != host.OS || t.Arch != host.Arch {
				return nil, fmt.Errorf("runArtifact %s: not built for the host (recorded by %s)", art.Name, s.Provenance.Package)
			}
			continue
		}
		if s.Framework < 0 || s.Framework >= len(rg.Frameworks) {
			return nil, fmt.Errorf("tool %s references framework %d, which does not exist (recorded by %s)", s.Tool, s.Framework, s.Provenance.Package)
		}
		if _, ok := rg.Frameworks[s.Framework].Tools[s.Tool]; !ok {
			if rg.Frameworks[s.Framework].Name == builtinToolchainName && isBuiltinToolchainTool(s.Tool) {
				return nil, fmt.Errorf("toolchain tool %s is unavailable: no zig or clang C compiler was found; pin zig in mod.kg Toolchain, set KIGUMI_ZIG, or put zig/clang on PATH", s.Tool)
			}
			return nil, fmt.Errorf("tool %s is not registered by framework %s (recorded by %s)", s.Tool, rg.Frameworks[s.Framework].Name, s.Provenance.Package)
		}
	}
	order, err := buildOrder(g)
	if err != nil {
		return nil, err
	}
	rg.Order = order
	return rg, nil
}

// buildOrder sorts artifacts and tool steps so every producer precedes its consumers.
func buildOrder(g *buildgraph.Graph) ([]string, error) {
	producer := func(file int) (string, bool, error) {
		if file < 0 || file >= len(g.Files) {
			return "", false, fmt.Errorf("build step references file %d, which does not exist", file)
		}
		f := g.Files[file]
		switch f.Kind {
		case "toolOutput":
			if f.ProducedBy < 0 || f.ProducedBy >= len(g.ToolSteps) {
				return "", false, fmt.Errorf("file %d is produced by tool step %d, which does not exist", file, f.ProducedBy)
			}
			return fmt.Sprintf("t%d", f.ProducedBy), true, nil
		case "artifactOutput":
			if f.Artifact < 0 || f.Artifact >= len(g.Artifacts) {
				return "", false, fmt.Errorf("file %d references artifact %d, which does not exist", file, f.Artifact)
			}
			return fmt.Sprintf("a%d", f.Artifact), true, nil
		}
		return "", false, nil
	}
	deps := map[string][]string{}
	var nodes []string
	for i, a := range g.Artifacts {
		id := fmt.Sprintf("a%d", i)
		nodes = append(nodes, id)
		for _, u := range a.Uses {
			if u < 0 || u >= len(g.Artifacts) {
				return nil, fmt.Errorf("artifact %s uses artifact %d, which does not exist", a.Name, u)
			}
			deps[id] = append(deps[id], fmt.Sprintf("a%d", u))
		}
		for _, f := range append(append([]int{}, a.ExtraSources...), a.LinkFiles...) {
			p, ok, err := producer(f)
			if err != nil {
				return nil, err
			}
			if ok {
				deps[id] = append(deps[id], p)
			}
		}
		if a.LinkerScript != nil {
			p, ok, err := producer(*a.LinkerScript)
			if err != nil {
				return nil, err
			}
			if ok {
				deps[id] = append(deps[id], p)
			}
		}
	}
	for i, s := range g.ToolSteps {
		id := fmt.Sprintf("t%d", i)
		nodes = append(nodes, id)
		if s.Kind == "artifact" {
			if s.Artifact < 0 || s.Artifact >= len(g.Artifacts) {
				return nil, fmt.Errorf("tool step %d references artifact %d, which does not exist", i, s.Artifact)
			}
			deps[id] = append(deps[id], fmt.Sprintf("a%d", s.Artifact))
		}
		for _, f := range s.Inputs {
			p, ok, err := producer(f)
			if err != nil {
				return nil, err
			}
			if ok {
				deps[id] = append(deps[id], p)
			}
		}
	}
	var order []string
	state := map[string]int{}
	var visit func(n string) error
	visit = func(n string) error {
		switch state[n] {
		case 2:
			return nil
		case 1:
			return fmt.Errorf("build steps depend on each other in a cycle at %s", n)
		}
		state[n] = 1
		for _, d := range deps[n] {
			if err := visit(d); err != nil {
				return err
			}
		}
		state[n] = 2
		order = append(order, n)
		return nil
	}
	for _, n := range nodes {
		if err := visit(n); err != nil {
			return nil, err
		}
	}
	return order, nil
}
