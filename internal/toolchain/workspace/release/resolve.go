package release

import (
	"fmt"
	"os"
	"path/filepath"

	"kigumi/internal/toolchain/module"
	"kigumi/internal/toolchain/module/acquire"
	"kigumi/internal/toolchain/version"
)

func (c *candidate) resolve() error {
	seeds, err := c.externalPins()
	if err != nil {
		return err
	}
	for i, t := range c.plan.Targets {
		member := c.members[0]
		for _, m := range c.members {
			if m.Path == t.Member {
				member = m
				break
			}
		}
		if err = c.graph(fmt.Sprintf("root-%d", i), "root", []Target{t}, member.Directory, member.Manifest, seeds); err != nil {
			return err
		}
		if err = c.consumer(fmt.Sprintf("consumer-%d", i), []Target{t}, seeds); err != nil {
			return err
		}
	}
	if len(c.plan.Targets) > 1 {
		return c.consumer("combined", c.plan.Targets, seeds)
	}
	return nil
}

type externalPins struct {
	lock     module.Lock
	bindings map[string][]module.LockEntry
}

func (p externalPins) matches(r module.Require) bool {
	request, err := module.NewRevisionRequest(r)
	if err != nil {
		return false
	}
	for _, entry := range p.bindings[r.Key()] {
		if entry.Revision != nil && entry.Revision.Request == request {
			return true
		}
	}
	return false
}

func (c *candidate) externalPins() (externalPins, error) {
	seed := externalPins{lock: module.Lock{Entries: map[string]module.LockEntry{}, Resolutions: map[string]module.ResolvedRevision{}}, bindings: map[string][]module.LockEntry{}}
	paths := []string{filepath.Join(c.source, filepath.Dir(c.plan.Workspace), "workspace.lock.kg")}
	for _, t := range c.plan.Targets {
		paths = append(paths, filepath.Join(c.source, t.Subdir, module.LockName))
	}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return seed, err
		}
		kind := module.LockKindModule
		if filepath.Base(path) == "workspace.lock.kg" {
			kind = module.LockKindWorkspace
		}
		state, err := module.DecodeLock(path, kind, data)
		if err != nil {
			return seed, err
		}
		view := state.LockView()
		for key, entry := range view.Entries {
			seed.bindings[key] = append(seed.bindings[key], entry)
		}
		for key, revision := range view.Resolutions {
			if revision.Request.Source.URL == module.RepoURLKey(module.Require{URL: c.plan.Targets[0].URL}) {
				continue
			}
			if prior, ok := seed.lock.Resolutions[key]; ok && prior.Commit != revision.Commit {
				return seed, fmt.Errorf("conflicting external pins for %s; regenerate the candidate locks", revision.Request.Version)
			}
			seed.lock.Resolutions[key] = revision
		}
	}
	return seed, nil
}

func (c *candidate) consumer(id string, targets []Target, seed externalPins) error {
	root := filepath.Join(c.output, id, "consumer")
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	mf := module.ModFile{Name: "release.consumer/" + id}
	text := fmt.Sprintf("Module { name: %q }\nToolchain {\n    kigumi: Kigumi { version: \">=0.1\" }\n    zig: Zig { version: %q }\n}\n", mf.Name, version.Zig)
	for _, t := range targets {
		r := module.Require{Name: t.Name, Version: t.Version}
		mf.Requires = append(mf.Requires, r)
		text += fmt.Sprintf("Require { name: %q, version: %q }\n", r.Name, r.Version)
	}
	if err := os.WriteFile(filepath.Join(root, module.ManifestName), []byte(text), 0o644); err != nil {
		return err
	}
	return c.graph(id, "consumer", targets, root, mf, seed)
}

func (c *candidate) graph(id, kind string, targets []Target, root string, mf module.ModFile, seed externalPins) error {
	out := filepath.Join(c.output, id)
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	compiler := c.opts.Compiler
	compiler.CacheDir = filepath.Join(c.scratch, id, "cache")
	compiler.Cwd = out
	git := c.opts.Git
	git.Transport = map[string]string{}
	for logical, actual := range c.opts.Git.Transport {
		if module.RepoURLKey(module.Require{URL: logical}) == module.RepoURLKey(module.Require{URL: c.plan.Targets[0].URL}) {
			continue
		}
		git.Transport[logical] = actual
	}
	git.Transport[c.plan.Targets[0].URL] = "file://" + filepath.ToSlash(c.repo)
	log, err := os.Create(filepath.Join(out, "acquire.log"))
	if err != nil {
		return err
	}
	defer log.Close()
	manifest, err := os.ReadFile(filepath.Join(root, module.ManifestName))
	if err != nil {
		return err
	}
	result, err := acquire.Run(acquire.Options{
		Context: c.opts.Context, Compiler: compiler, Git: git, Output: log,
		Lock: seed.lock, ReuseResolution: seed.matches, Kind: module.LockKindModule, Inputs: module.LockInputsDigest(module.LockResolverOrderedV1, [][]byte{manifest}, nil),
		Select: func(resolve module.VersionResolver) (*module.Selection, error) {
			return module.SelectVersionsResolved(compiler, mf, module.Local{}, resolve)
		},
	})
	if err != nil {
		return fmt.Errorf("%s: %w", id, err)
	}
	lockPath := filepath.Join(out, module.LockName)
	if err = module.WriteLockStateFile(lockPath, result.State); err != nil {
		return err
	}
	data, err := os.ReadFile(lockPath)
	if err != nil {
		return err
	}
	graph := Graph{ID: id, Kind: kind, Lock: filepath.ToSlash(filepath.Join(id, module.LockName)), LockDigest: module.LockBytesDigest(data), Bindings: result.State.Locks, Resolutions: result.State.Resolutions, Sources: result.State.Sources}
	for _, t := range targets {
		graph.Members = append(graph.Members, t.Member)
	}
	c.plan.Graphs = append(c.plan.Graphs, graph)
	c.plan.Checks = append(c.plan.Checks, Check{Graph: id, Name: "cold dependency resolution", Status: "passed", Command: []string{"get", "--no-local", "--no-workspace"}})
	return c.validate(Validation{Context: c.opts.Context, Graph: graph, Root: root, LockPath: lockPath, Output: out, Compiler: compiler, Targets: targets})
}
