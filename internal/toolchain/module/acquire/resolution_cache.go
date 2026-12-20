package acquire

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"kigumi/internal/toolchain/module"
)

func (f *fetcher) restoreManifests() error {
	keys := make([]string, 0, len(f.used))
	for key := range f.used {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if err := f.restoreManifest(key); err != nil {
			return err
		}
	}
	return nil
}

func (f *fetcher) restoreManifest(key string) error {
	revision := f.revisions[key]
	path, err := module.RevisionManifestCache(f.options.Compiler, revision)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if err == nil {
		if module.LockBytesDigest(data) != revision.Manifest {
			return fmt.Errorf("%s: cached revision manifest digest mismatch; remove %s and run `kigumi get`", revision.Request.Source.Name, path)
		}
		return nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	r := module.WithResolvedRevision(f.requests[key], revision)
	dir, err := module.CacheDir(f.options.Compiler, r)
	if err != nil {
		return err
	}
	if !module.CacheReady(dir) {
		if err := f.checkFetch(r); err != nil {
			return err
		}
		fetch := r.WithVersion(revision.Commit.String())
		commit, err := f.git.Clone(fetch, dir)
		if err != nil {
			return err
		}
		if module.TagCommit(commit) != revision.Commit.String() {
			return fmt.Errorf("%s: fetched commit differs from recorded revision", r.Name)
		}
	}
	revision.ManifestData, err = os.ReadFile(filepath.Join(dir, module.ManifestName))
	if err != nil {
		return err
	}
	return module.StoreRevisionManifest(f.options.Compiler, revision)
}
