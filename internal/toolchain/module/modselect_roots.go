package module

import (
	"errors"
	"fmt"
	"strings"

	buildconfig "kigumi/internal/toolchain/config"
)

func selectRoots(o buildconfig.CompilerOptions, roots []SelectionRoot, local Local, members map[string]SelectionRoot, resolve VersionResolver) (*Selection, error) {
	max := map[string]Require{}
	by := map[string]string{}
	manifests := map[manifestKey]ModFile{}
	dirs := map[manifestKey]string{}
	visited := map[manifestKey]bool{}
	var queue []Require
	type deferredMissing struct {
		err           error
		parentKey     string
		parentVersion string
		reqKey        string
		reqVersion    string
	}
	var deferred []deferredMissing
	type upgradeOrigin struct {
		key, version string
	}
	origin := map[string]upgradeOrigin{}

	claims := urlClaims{}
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

	type resolveResult struct {
		req Require
		err error
	}
	resolveCache := map[Require]resolveResult{}
	resolveOnce := func(r Require) (Require, error) {
		if resolve == nil {
			return r, nil
		}
		if result, ok := resolveCache[r]; ok {
			return result.req, result.err
		}
		resolved, err := resolve(r)
		resolveCache[r] = resolveResult{req: resolved, err: err}
		return resolved, err
	}

	normalize := func(r Require, from string, isRoot bool, claims urlClaims) (Require, string, bool, bool, error) {
		if r.Alias != "" && len(members) > 0 {
			for _, root := range roots {
				name := root.Manifest.Name
				if prefixOverlap(r.Alias, name) {
					return Require{}, "", false, false, fmt.Errorf("alias %s in %s overlaps workspace member %s; choose a disjoint import prefix", r.Alias, from, name)
				}
			}
		}
		if err := claims.claim(r, from, isRoot); err != nil {
			return Require{}, "", false, false, err
		}
		if r.URL == "" && rootURLs[r.Key()] != "" {
			r.URL = rootURLs[r.Key()]
		}
		localDir, replaced := local.Replacement(r)
		member, isMember := members[r.Name]
		if isMember {
			if r.URL != "" && RepoURLKey(r) != RepoURLKey(Require{Name: r.Name}) {
				return Require{}, "", false, false, fmt.Errorf("workspace member %s has a conflicting source %s in %s; remove the URL or use the name-derived repository", r.Name, r.URL, from)
			}
			localDir, replaced = member.Directory, true
			r = r.WithVersion("workspace")
		}
		if replaced {
			if !isMember && r.IsRange() {
				r = r.WithVersion(localVersion)
			}
		} else if resolve != nil {
			resolved, err := resolveOnce(r)
			if err != nil {
				return Require{}, "", false, false, fmt.Errorf("dependency %s %s: %w", DescribeRequire(r), r.Version, err)
			}
			if resolved.Version == "" {
				return Require{}, "", false, false, fmt.Errorf("dependency %s %s: resolver returned no concrete version", DescribeRequire(r), r.Version)
			}
			if r.IsRange() && !RangeAcceptsRevision(r.Range, resolved.Version, resolved.Revision) {
				return Require{}, "", false, false, fmt.Errorf("dependency %s %s: locked version %s does not satisfy the range", DescribeRequire(r), r.Version, resolved.Version)
			}
			r = resolved
		} else if r.IsRange() {
			return Require{}, "", false, false, fmt.Errorf("dependency %s %s: a semver range needs a locked version; run `kigumi get`", DescribeRequire(r), r.Version)
		} else if IsCommitHash(r.Version) {
			return Require{}, "", false, false, &MissingResolutionError{Require: r}
		}
		return r, localDir, replaced, isMember, nil
	}

	addRequire := func(dst map[string]Require, by map[string]string, r Require, from string, replaced, isMember bool) error {
		key := r.Key()
		if previous, ok := dst[key]; ok && previous.Name != r.Name {
			return fmt.Errorf("dependency key %s names both %s (from %s) and %s (from %s); aliases must be unique across the graph", key, previous.Name, by[key], r.Name, from)
		}
		if isMember {
			if _, exists := dst[key]; !exists {
				dst[key], by[key] = r, from
			}
			return nil
		}
		return mergeRequire(dst, by, r, from, replaced)
	}

	loadManifest := func(r Require) (ModFile, string, manifestKey, error) {
		localDir, replaced := local.Replacement(r)
		if member, ok := members[r.Name]; ok {
			localDir, replaced = member.Directory, true
			mk := manifestKeyOf(r, localDir, replaced)
			return member.Manifest, member.Directory, mk, nil
		}
		mk := manifestKeyOf(r, localDir, replaced)
		if mf, ok := manifests[mk]; ok {
			return mf, dirs[mk], mk, nil
		}
		dir, missing, err := DepDir(o, local, r, true)
		if err != nil && (r.Revision == nil || local.Vendor == "") {
			return ModFile{}, "", mk, err
		}
		if missing && r.Revision == nil {
			return ModFile{}, "", mk, &MissingError{Require: r}
		}
		mf, ok, err := readRevisionManifest(o, local, r, dir)
		if err != nil {
			return ModFile{}, "", mk, err
		}
		if ok && mf.Name != "" && mf.Name != r.Name {
			return ModFile{}, "", mk, fmt.Errorf("dependency %s: its %s names the module %q", r.Name, ManifestName, mf.Name)
		}
		manifests[mk] = mf
		dirs[mk] = dir
		return mf, dir, mk, nil
	}

	visit := func(r Require, from string, isRoot bool, parentKey, parentVersion string) error {
		if previous, ok := max[r.Key()]; ok && previous.Name != r.Name {
			return fmt.Errorf("dependency key %s names both %s (from %s) and %s (from %s); aliases must be unique across the graph", r.Key(), previous.Name, by[r.Key()], r.Name, from)
		}
		r, localDir, replaced, isMember, err := normalize(r, from, isRoot, claims)
		if err != nil {
			var missing *lockMissingRevisionError
			if !isRoot && errors.As(err, &missing) {
				deferred = append(deferred, deferredMissing{err: err, parentKey: parentKey, parentVersion: parentVersion, reqKey: r.Key(), reqVersion: r.Version})
				return nil
			}
			return err
		}
		before, hadBefore := max[r.Key()]
		if err := addRequire(max, by, r, from, replaced, isMember); err != nil {
			return err
		}
		after := max[r.Key()]
		if !hadBefore || !sameRequireVersion(before, after) {
			origin[r.Key()] = upgradeOrigin{key: parentKey, version: parentVersion}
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
			if err := visit(r, from, true, "", ""); err != nil {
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
		mf, dir, mk, err := loadManifest(r)
		if err != nil {
			return nil, err
		}
		manifests[mk] = mf
		dirs[mk] = dir
		for i, sub := range mf.Requires {
			from := r.Name
			if len(members) > 0 {
				from = requirementLocation(SelectionRoot{Manifest: mf, Directory: dir}, i)
			}
			if err := visit(sub, from, false, r.Key(), r.Version); err != nil {
				return nil, err
			}
		}
	}

	recompute := func(selected map[string]Require, selectedOrigin map[string]upgradeOrigin) (map[string]Require, map[string]string, map[string]bool, map[string]bool, map[string]upgradeOrigin, error) {
		nextMax := map[string]Require{}
		nextBy := map[string]string{}
		nextLocal := map[string]bool{}
		nextResolutions := map[string]bool{}
		nextOrigin := map[string]upgradeOrigin{}
		finalClaims := urlClaims{}
		expanded := map[string]bool{}
		var work []Require
		record := func(q Require, replaced bool) {
			if replaced {
				nextLocal[q.Key()] = true
			}
			if q.Revision != nil {
				nextResolutions[LockResolutionID(LockSourceID(q.Revision.Request.Source), q.Revision.Request.Version)] = true
			}
		}
		floorAllowed := func(key string) bool {
			o, ok := selectedOrigin[key]
			if !ok || o.key == "" {
				return true
			}
			parent, present := selected[o.key]
			return !present || parent.Version == o.version
		}
		add := func(r Require, from string, isRoot bool, src upgradeOrigin) error {
			if previous, ok := nextMax[r.Key()]; ok && previous.Name != r.Name {
				return fmt.Errorf("dependency key %s names both %s (from %s) and %s (from %s); aliases must be unique across the graph", r.Key(), previous.Name, nextBy[r.Key()], r.Name, from)
			}
			before, hadBefore := nextMax[r.Key()]
			r, _, replaced, isMember, err := normalize(r, from, isRoot, finalClaims)
			if err != nil {
				return err
			}
			record(r, replaced)
			if err := addRequire(nextMax, nextBy, r, from, replaced, isMember); err != nil {
				return err
			}
			var floor Require
			haveFloor := false
			if f, ok := selected[r.Key()]; ok && f.Name == r.Name && !isMember && floorAllowed(r.Key()) {
				floor, haveFloor = f, true
				_, floorReplaced := local.Replacement(floor)
				record(floor, floorReplaced)
				if err := addRequire(nextMax, nextBy, floor, by[r.Key()], floorReplaced, false); err != nil {
					return err
				}
			}
			winner := nextMax[r.Key()]
			if !hadBefore || !sameRequireVersion(before, winner) {
				if haveFloor && sameRequireVersion(winner, floor) {
					nextOrigin[r.Key()] = selectedOrigin[r.Key()]
				} else if sameRequireVersion(winner, r) {
					nextOrigin[r.Key()] = src
				}
			}
			work = append(work, r)
			return nil
		}
		for _, root := range roots {
			for i, r := range root.Manifest.Requires {
				from := requirementLocation(root, i)
				if err := add(r, from, true, upgradeOrigin{}); err != nil {
					return nil, nil, nil, nil, nil, err
				}
			}
		}
		for len(work) > 0 {
			r := work[0]
			work = work[1:]
			key := r.Key()
			if expanded[key] {
				continue
			}
			expanded[key] = true
			active, ok := selected[key]
			if !ok {
				continue
			}
			mf, dir, mk, err := loadManifest(active)
			if err != nil {
				return nil, nil, nil, nil, nil, err
			}
			manifests[mk] = mf
			dirs[mk] = dir
			for i, sub := range mf.Requires {
				from := active.Name
				if len(members) > 0 {
					from = requirementLocation(SelectionRoot{Manifest: mf, Directory: dir}, i)
				}
				if err := add(sub, from, false, upgradeOrigin{key: key, version: active.Version}); err != nil {
					return nil, nil, nil, nil, nil, err
				}
			}
		}
		return nextMax, nextBy, nextLocal, nextResolutions, nextOrigin, nil
	}

	selected := max
	selectedOrigin := origin
	var localKeys, resolutions map[string]bool
	for iteration := 0; ; iteration++ {
		nextMax, nextBy, nextLocal, nextResolutions, nextOrigin, err := recompute(selected, selectedOrigin)
		if err != nil {
			return nil, err
		}
		if sameSelectionRequires(nextMax, selected) {
			max, by = nextMax, nextBy
			localKeys, resolutions = nextLocal, nextResolutions
			break
		}
		if iteration >= 1000 {
			return nil, fmt.Errorf("dependency selection did not converge")
		}
		selected, selectedOrigin = nextMax, nextOrigin
		by = nextBy
	}

	ranges := map[string][]*VersionRange{}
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
					if !RangeAcceptsRevision(rng, r.Version, r.Revision) {
						return nil, fmt.Errorf("dependency %s: selected %s does not satisfy every range request", DescribeRequire(r), r.Version)
					}
				}
			}
		}
	}
	for _, d := range deferred {
		if parent, ok := sel.Requires[d.parentKey]; ok && parent.Version == d.parentVersion {
			if picked, ok := sel.Requires[d.reqKey]; ok && picked.Version != d.reqVersion {
				continue
			}
			return nil, d.err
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

func sameSelectionRequires(a, b map[string]Require) bool {
	if len(a) != len(b) {
		return false
	}
	for key, ra := range a {
		rb, ok := b[key]
		if !ok || !sameSelectedRequire(ra, rb) {
			return false
		}
	}
	return true
}

func sameRequireVersion(a, b Require) bool {
	if a.Name != b.Name || a.Version != b.Version {
		return false
	}
	if (a.Revision == nil) != (b.Revision == nil) {
		return false
	}
	if a.Revision != nil {
		return resolvedRevisionID(a.Revision) == resolvedRevisionID(b.Revision) &&
			a.Revision.Version.String() == b.Revision.Version.String()
	}
	return true
}

func sameSelectedRequire(a, b Require) bool {
	if a.Name != b.Name || a.Version != b.Version || a.URL != b.URL || a.Alias != b.Alias {
		return false
	}
	if (a.Range == nil) != (b.Range == nil) || a.Range != nil && a.Range.String() != b.Range.String() {
		return false
	}
	if (a.Revision == nil) != (b.Revision == nil) {
		return false
	}
	if a.Revision != nil {
		return resolvedRevisionID(a.Revision) == resolvedRevisionID(b.Revision) &&
			a.Revision.Version.String() == b.Revision.Version.String()
	}
	return true
}
