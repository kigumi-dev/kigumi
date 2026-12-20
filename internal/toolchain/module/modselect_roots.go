package module

import (
	"fmt"
	"strings"

	buildconfig "kigumi/internal/toolchain/config"
)

func selectRoots(o buildconfig.CompilerOptions, roots []SelectionRoot, local Local, members map[string]SelectionRoot, resolve VersionResolver) (*Selection, error) {
	max := map[string]Require{}
	by := map[string]string{}
	manifests := map[manifestKey]ModFile{}
	visited := map[manifestKey]bool{}
	var queue []Require

	claims := urlClaims{}
	ranges := map[string][]*VersionRange{}
	localKeys := map[string]bool{}
	resolutions := map[string]bool{}
	rootURLs := map[string]string{}
	for _, root := range roots {
		for _, r := range root.Manifest.Requires {
			if r.URL != "" {
				rootURLs[r.Key()] = r.URL
			}
		}
	}
	manifestKeyOf := func(r Require, localDir string, replaced bool) manifestKey {
		if !replaced {
			localDir = ""
		}
		return manifestKey{key: r.Key(), name: r.Name, version: r.Version, local: localDir}
	}
	visit := func(r Require, from string, isRoot bool) error {
		if r.Alias != "" && len(members) > 0 {
			for _, root := range roots {
				name := root.Manifest.Name
				if prefixOverlap(r.Alias, name) {
					return fmt.Errorf("alias %s in %s overlaps workspace member %s; choose a disjoint import prefix", r.Alias, from, name)
				}
			}
		}
		if previous, ok := max[r.Key()]; ok && previous.Name != r.Name {
			return fmt.Errorf("dependency key %s names both %s (from %s) and %s (from %s); aliases must be unique across the graph", r.Key(), previous.Name, by[r.Key()], r.Name, from)
		}
		if err := claims.claim(r, from, isRoot); err != nil {
			return err
		}
		if r.URL == "" && rootURLs[r.Key()] != "" {
			r.URL = rootURLs[r.Key()]
		}
		localDir, replaced := local.Replacement(r)
		member, isMember := members[r.Name]
		if isMember {
			if r.URL != "" && RepoURLKey(r) != RepoURLKey(Require{Name: r.Name}) {
				return fmt.Errorf("workspace member %s has a conflicting source %s in %s; remove the URL or use the name-derived repository", r.Name, r.URL, from)
			}
			localDir, replaced = member.Directory, true
			r = r.WithVersion("workspace")
		}
		if replaced {
			localKeys[r.Key()] = true
			if !isMember && r.IsRange() {
				r = r.WithVersion(localVersion)
			}
		} else if resolve != nil {
			resolved, err := resolve(r)
			if err != nil {
				return fmt.Errorf("dependency %s %s: %w", DescribeRequire(r), r.Version, err)
			}
			if resolved.Version == "" {
				return fmt.Errorf("dependency %s %s: resolver returned no concrete version", DescribeRequire(r), r.Version)
			}
			if r.IsRange() && !r.Range.AcceptsString(resolved.Version) {
				return fmt.Errorf("dependency %s %s: locked version %s does not satisfy the range", DescribeRequire(r), r.Version, resolved.Version)
			}
			r = resolved
			if r.Revision != nil {
				resolutions[LockResolutionID(LockSourceID(r.Revision.Request.Source), r.Revision.Request.Version)] = true
			}
		} else if r.IsRange() {
			return fmt.Errorf("dependency %s %s: a semver range needs a locked version; run `kigumi get`", DescribeRequire(r), r.Version)
		} else if IsCommitHash(r.Version) {
			return &MissingResolutionError{Require: r}
		}
		if isMember {
			if _, exists := max[r.Key()]; !exists {
				max[r.Key()], by[r.Key()] = r, from
			}
		} else if err := mergeRequire(max, by, r, from, replaced); err != nil {
			return err
		}
		mk := manifestKeyOf(r, localDir, replaced)
		if visited[mk] {
			return nil
		}
		visited[mk] = true
		queue = append(queue, r)
		return nil
	}

	for _, root := range roots {
		for i, r := range root.Manifest.Requires {
			from := requirementLocation(root, i)
			if err := visit(r, from, true); err != nil {
				return nil, err
			}
		}
	}
	for len(queue) > 0 {
		r := queue[0]
		queue = queue[1:]
		if winner, ok := max[r.Key()]; ok && winner.Version != r.Version {
			continue
		}
		var mf ModFile
		var dir string
		localDir, replaced := local.Replacement(r)
		if member, ok := members[r.Name]; ok {
			mf, dir = member.Manifest, member.Directory
			localDir, replaced = dir, true
		} else {
			var missing bool
			var err error
			dir, missing, err = DepDir(o, local, r, true)
			if err != nil && (r.Revision == nil || local.Vendor == "") {
				return nil, err
			}
			if missing && r.Revision == nil {
				return nil, &MissingError{Require: r}
			}
			var ok bool
			mf, ok, err = readRevisionManifest(o, local, r, dir)
			if err != nil {
				return nil, err
			}
			if ok && mf.Name != "" && mf.Name != r.Name {
				return nil, fmt.Errorf("dependency %s: its %s names the module %q", r.Name, ManifestName, mf.Name)
			}
		}
		manifests[manifestKeyOf(r, localDir, replaced)] = mf
		for i, sub := range mf.Requires {
			from := r.Name
			if len(members) > 0 {
				from = requirementLocation(SelectionRoot{Manifest: mf, Directory: dir}, i)
			}
			if err := visit(sub, from, false); err != nil {
				return nil, err
			}
		}
	}

	for _, root := range roots {
		for _, r := range root.Manifest.Requires {
			if r.IsRange() && !localKeys[r.Key()] {
				ranges[r.Key()] = append(ranges[r.Key()], r.Range)
			}
		}
	}
	manifestOf := func(r Require) ModFile {
		if member, ok := members[r.Name]; ok {
			return member.Manifest
		}
		localDir, replaced := local.Replacement(r)
		return manifests[manifestKeyOf(r, localDir, replaced)]
	}
	for _, r := range max {
		mf := manifestOf(r)
		for _, sub := range mf.Requires {
			if sub.IsRange() && !localKeys[sub.Key()] {
				ranges[sub.Key()] = append(ranges[sub.Key()], sub.Range)
			}
		}
	}
	edges := map[string][]string{}
	for _, root := range roots {
		for _, r := range root.Manifest.Requires {
			edges[DisplayName(root.Manifest)] = append(edges[DisplayName(root.Manifest)], r.Key())
		}
	}
	for key, r := range max {
		mf := manifestOf(r)
		for _, sub := range mf.Requires {
			edges[key] = append(edges[key], sub.Key())
		}
	}
	for _, root := range roots {
		if chain := findCycle(edges, DisplayName(root.Manifest)); chain != nil {
			return nil, fmt.Errorf("dependency cycle: %s", strings.Join(chain, " -> "))
		}
	}

	reachable := map[string]bool{}
	var walk func(n string)
	walk = func(n string) {
		if reachable[n] {
			return
		}
		reachable[n] = true
		for _, m := range edges[n] {
			walk(m)
		}
	}
	for _, root := range roots {
		walk(DisplayName(root.Manifest))
	}

	sel := &Selection{Requires: map[string]Require{}, By: map[string]string{}, Resolutions: resolutions}
	for name, r := range max {
		if reachable[name] {
			sel.Requires[name], sel.By[name] = r, by[name]
			if !localKeys[name] {
				for _, rng := range ranges[name] {
					if !rng.AcceptsString(r.Version) {
						return nil, fmt.Errorf("dependency %s: selected %s does not satisfy every range request", DescribeRequire(r), r.Version)
					}
				}
			}
		}
	}
	for _, root := range roots {
		if err := checkSelectionAliases(root.Manifest.Name, sel); err != nil {
			return nil, err
		}
	}
	if err := checkVersionOrigins(sel); err != nil {
		return nil, err
	}
	if err := checkVendor(local, sel); err != nil {
		return nil, err
	}
	if len(members) > 0 {
		if err := describeSelection(o, roots, members, manifests, sel); err != nil {
			return nil, err
		}
	}
	return sel, nil
}
