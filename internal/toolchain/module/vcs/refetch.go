package vcs

import (
	"os"
	"path/filepath"
	"strings"

	"kigumi/internal/base/errors"
	"kigumi/internal/toolchain/module"
)

// RemoteTagCommit resolves r's tag on the remote without cloning it.
func (g Git) RemoteTagCommit(r module.Require) (string, error) {
	url, subdir, ok := module.RepoOf(r)
	if !ok {
		return "", errors.NewErrf("dependency %s %s: cannot derive its repository; give `url` in the Require", r.Name, r.Version)
	}
	if err := checkRequire(r, url); err != nil {
		return "", err
	}
	url, transportErr := g.transportURL(url)
	if transportErr != nil {
		return "", transportErr
	}
	parsed, err := module.ParseRequestVersion(r.Version)
	if err != nil {
		return "", errors.WrapErrf(err, "dependency %s %s: not a tag", r.Name, r.Version)
	}
	if parsed.Kind != module.RequestVersionTag {
		return "", errors.NewErrf("dependency %s %s: %s request has no remote tag", r.Name, r.Version, parsed.Kind)
	}
	tag := module.TagOf(subdir, r.Version)
	ref := "refs/tags/" + tag
	ls, err := g.command("ls-remote", "--tags", "--", url, ref, ref+"^{}")
	if err != nil {
		return "", err
	}
	out, err := ls.Output()
	if err != nil {
		return "", errors.WrapErrf(err, "git ls-remote %s", url)
	}
	var plain string
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		commit, got, ok := strings.Cut(line, "\t")
		if !ok {
			continue
		}
		// ^{} is the annotated tag's dereferenced commit; prefer it.
		if got == ref+"^{}" {
			return commit, nil
		}
		if got == ref {
			plain = commit
		}
	}
	if plain == "" {
		return "", errors.NewErrf("%s has no tag %s", url, tag)
	}
	return plain, nil
}

// Refetch clones r fresh and swaps it in for dir through unique staging
// directories next to the cache entry, so concurrent refetches cannot share a
// temporary path and a failed swap restores the previous entry.
func (g Git) Refetch(r module.Require, dir string) (string, error) {
	parent, base := filepath.Dir(dir), filepath.Base(dir)
	work, err := os.MkdirTemp(parent, "."+base+".refetch-")
	if err != nil {
		return "", errors.WrapErr(err, "create refetch staging directory")
	}
	defer os.RemoveAll(work)
	tmp := filepath.Join(work, "new")
	commit, err := g.Clone(r, tmp)
	if err != nil {
		return "", err
	}
	asideParent, err := os.MkdirTemp(parent, "."+base+".stale-")
	if err != nil {
		return "", errors.WrapErr(err, "create stale cache directory")
	}
	aside := filepath.Join(asideParent, "entry")
	if err := os.Rename(dir, aside); err != nil {
		os.RemoveAll(asideParent)
		return "", errors.WrapErr(err, "set aside the previous cache entry")
	}
	if err := os.Rename(tmp, dir); err != nil {
		if restoreErr := os.Rename(aside, dir); restoreErr != nil {
			return "", errors.WrapErrf(errors.Join(err, restoreErr), "publish the updated cache entry and restore the previous one")
		}
		os.RemoveAll(asideParent)
		return "", errors.WrapErr(err, "publish the updated cache entry")
	}
	os.RemoveAll(asideParent)
	return commit, nil
}
