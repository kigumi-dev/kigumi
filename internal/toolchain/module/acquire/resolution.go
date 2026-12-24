package acquire

import (
	"fmt"

	"kigumi/internal/toolchain/module"
)

func (f *fetcher) resolved(r module.Require) (module.Require, error) {
	if !f.update {
		if err := module.CheckLockedSource(f.lock, r); err != nil {
			return module.Require{}, err
		}
	}
	if r.IsRange() {
		if resolved, ok := f.ranges[r.Key()+"\x00"+r.Version]; ok {
			return resolved, nil
		}
		return module.Require{}, &module.MissingResolutionError{Require: r}
	}
	key := module.ResolutionKey(r)
	f.requests[key] = r
	if revision, ok := f.revisions[key]; ok {
		f.used[key] = true
		return module.WithResolvedRevision(r, revision), nil
	}
	if !f.update && !module.IsCommitHash(r.Version) || !f.refresh && module.IsCommitHash(r.Version) {
		if revision, ok := f.lock.Resolutions[key]; ok && (f.options.ReuseResolution == nil || f.options.ReuseResolution(r)) {
			f.revisions[key] = revision
			f.used[key] = true
			return module.WithResolvedRevision(r, revision), nil
		}
	}
	return module.Require{}, &module.MissingResolutionError{Require: r}
}

func (f *fetcher) resolveMissing(r module.Require) error {
	original := r
	if r.IsRange() {
		if !f.update {
			if e, ok := f.lock.Entries[r.Key()]; ok && e.Name == r.Name && e.Alias == r.Alias && module.RangeAcceptsRevision(r.Range, e.Version, e.Revision) && e.Revision != nil {
				f.ranges[r.Key()+"\x00"+r.Version] = module.WithResolvedRevision(r, *e.Revision)
				key := module.ResolutionKey(module.Require{Name: r.Name, Version: e.Revision.Request.Version, URL: r.URL})
				f.revisions[key], f.used[key] = *e.Revision, true
				f.requests[key] = r.WithVersion(e.Revision.Request.Version)
				return nil
			}
		}
		if err := f.checkFetch(r); err != nil {
			return err
		}
		version, err := f.git.LatestTagMatching(r, r.Range)
		if err != nil {
			return err
		}
		r = r.WithVersion(version)
	}
	if err := f.checkFetch(r); err != nil {
		return err
	}
	revision, err := f.git.ResolveRevision(r)
	if err != nil {
		return err
	}
	if err := revision.Validate(); err != nil {
		return err
	}
	if err := module.StoreRevisionManifest(f.options.Compiler, revision); err != nil {
		return err
	}
	key := module.ResolutionKey(r)
	f.requests[key] = r
	f.revisions[key] = revision
	f.used[key] = true
	if original.IsRange() {
		f.ranges[original.Key()+"\x00"+original.Version] = module.WithResolvedRevision(original, revision)
	}
	return nil
}

func (f *fetcher) lockState(inputs string) (module.LockState, error) {
	state := module.EmptyLockState(f.options.Kind)
	state.Inputs = inputs
	sources := map[string]bool{}
	for key := range f.used {
		revision := f.revisions[key]
		sourceID := module.LockSourceID(revision.Request.Source)
		if !sources[sourceID] {
			state.Sources = append(state.Sources, module.LockSource{ID: sourceID, Identity: revision.Request.Source})
			sources[sourceID] = true
		}
		res := module.LockResolution{ID: key, SourceID: sourceID, Requested: revision.Request.Version, Version: revision.Version, Commit: revision.Commit, Time: revision.Time, Manifest: revision.Manifest, Base: revision.Base}
		if request, err := module.ParseRequestVersion(res.Requested); err == nil && request.Kind == module.RequestVersionTag {
			res.Tag = module.TagOf(revision.Request.Source.Subdir, res.Requested)
		}
		state.Resolutions = append(state.Resolutions, res)
	}
	for _, e := range f.next.Entries {
		if e.Revision == nil {
			return module.LockState{}, fmt.Errorf("dependency %s has no revision evidence", e.Name)
		}
		r := e.Revision
		sourceID := module.LockSourceID(r.Request.Source)
		state.Locks = append(state.Locks, module.LockBinding{Name: e.Name, Alias: e.Alias, SourceID: sourceID, ResolutionID: module.LockResolutionID(sourceID, r.Request.Version), Version: r.Version, Commit: r.Commit, Hash: e.Hash, URL: e.URL})
	}
	f.preserveReplaced(&state)
	state.SortRecords()
	return state, state.Validate()
}

func (f *fetcher) preserveReplaced(state *module.LockState) {
	prev := f.options.Previous
	if len(prev.Locks) == 0 || len(f.replaced) == 0 {
		return
	}
	locked := map[string]bool{}
	for _, lk := range state.Locks {
		locked[lk.Key()] = true
	}
	sources := map[string]module.LockSource{}
	for _, src := range state.Sources {
		sources[src.ID] = src
	}
	resolutions := map[string]module.LockResolution{}
	for _, res := range state.Resolutions {
		resolutions[res.ID] = res
	}
	prevSources := map[string]module.LockSource{}
	for _, src := range prev.Sources {
		prevSources[src.ID] = src
	}
	prevResolutions := map[string]module.LockResolution{}
	for _, res := range prev.Resolutions {
		prevResolutions[res.ID] = res
	}
	replacedSources := map[string]bool{}
	for _, lk := range prev.Locks {
		if f.replaced[lk.Key()] && lk.SourceID != "" {
			replacedSources[lk.SourceID] = true
		}
	}
	for _, lk := range prev.Locks {
		key := lk.Key()
		if !f.replaced[key] || locked[key] {
			continue
		}
		if lk.SourceID != "" {
			src, ok := prevSources[lk.SourceID]
			if !ok {
				continue
			}
			if have, ok := sources[lk.SourceID]; ok && have != src {
				continue
			}
		}
		if lk.ResolutionID != "" {
			res, ok := prevResolutions[lk.ResolutionID]
			if !ok {
				continue
			}
			if have, ok := resolutions[lk.ResolutionID]; ok && !sameLockResolution(have, res) {
				continue
			}
		}
		if lk.SourceID != "" {
			if _, ok := sources[lk.SourceID]; !ok {
				sources[lk.SourceID] = prevSources[lk.SourceID]
				state.Sources = append(state.Sources, prevSources[lk.SourceID])
			}
		}
		if lk.ResolutionID != "" {
			if _, ok := resolutions[lk.ResolutionID]; !ok {
				resolutions[lk.ResolutionID] = prevResolutions[lk.ResolutionID]
				state.Resolutions = append(state.Resolutions, prevResolutions[lk.ResolutionID])
			}
		}
		state.Locks = append(state.Locks, lk)
		locked[key] = true
	}
	for _, res := range prev.Resolutions {
		if _, ok := sources[res.SourceID]; !ok && !replacedSources[res.SourceID] {
			continue
		}
		if _, ok := resolutions[res.ID]; ok {
			continue
		}
		src, ok := prevSources[res.SourceID]
		if !ok {
			continue
		}
		if have, ok := sources[res.SourceID]; ok && have != src {
			continue
		}
		if _, ok := sources[res.SourceID]; !ok {
			sources[res.SourceID] = src
			state.Sources = append(state.Sources, src)
		}
		resolutions[res.ID] = res
		state.Resolutions = append(state.Resolutions, res)
	}
}

func sameLockResolution(a, b module.LockResolution) bool {
	if a.ID != b.ID || a.SourceID != b.SourceID || a.Requested != b.Requested ||
		a.Version != b.Version || a.Commit != b.Commit || !a.Time.Equal(b.Time) ||
		a.Manifest != b.Manifest || a.Tag != b.Tag {
		return false
	}
	if (a.Base == nil) != (b.Base == nil) {
		return false
	}
	if a.Base != nil && *a.Base != *b.Base {
		return false
	}
	return true
}
