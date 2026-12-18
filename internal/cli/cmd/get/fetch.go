package get

import (
	stderrors "errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"kigumi/internal/base/errors"
	"kigumi/internal/cli/session"
	"kigumi/internal/toolchain/module"
	"kigumi/internal/toolchain/module/vcs"
)

type fetcher struct {
	io      session.IO
	git     vcs.Git
	update  bool
	refresh bool
	// lock is what the lock file said before; next is what it will say.
	lock, next module.Lock
	local      module.Local
	revisions  map[string]module.ResolvedRevision
	used       map[string]bool
	ranges     map[string]module.Require
	requests   map[string]module.Require
	// after collects each resolved dependency's native declarations for the consent diff against snapshotNative.
	after map[string]module.ModFile
}

// module fetches until minimal version selection closes; a mod.local.kg Replace applies to the root only and is never locked.
func (f *fetcher) module(mf module.ModFile) error {
	var sel *module.Selection
	for {
		var err error
		sel, err = module.SelectVersionsResolved(session.CompilerOptions(), mf, f.local, f.resolved)
		if err == nil {
			break
		}
		var revision *module.MissingResolutionError
		if stderrors.As(err, &revision) {
			if err := f.resolveMissing(revision.Require); err != nil {
				return err
			}
			continue
		}
		var missing *module.MissingError
		if !stderrors.As(err, &missing) {
			return err
		}
		dir, _, err := module.DepDir(session.CompilerOptions(), f.local, missing.Require, true)
		if err != nil {
			return err
		}
		if err := f.cached(missing.Require, dir, true); err != nil {
			return err
		}
	}
	for _, key := range sel.Names() {
		r := sel.Requires[key]
		dir, missing, err := module.DepDir(session.CompilerOptions(), f.local, r, true)
		if err != nil {
			return errors.WrapErr(err, "resolve dependency")
		}
		if _, replaced := f.local.Replacement(r); replaced {
			fmt.Fprintf(f.io.Err, "%s %s: %s (replace)\n", module.DescribeRequire(r), r.Version, dir)
		} else if err := f.cached(r, dir, missing); err != nil {
			return err
		}
		if depMf, ok, err := module.ReadModFile(dir); err != nil {
			return errors.WrapErr(err, "read dependency manifest")
		} else if ok {
			f.native(key, depMf)
		}
	}
	for key := range f.next.Entries {
		if _, ok := sel.Requires[key]; !ok {
			delete(f.next.Entries, key)
		}
	}
	return f.restoreManifests()
}

// native lists what a dependency adds to the link line, so the root sees what it trusts, and records it for the diff. key is the effective (possibly aliased) dependency key.
func (f *fetcher) native(key string, mf module.ModFile) {
	if f.after != nil {
		f.after[key] = mf
	}
	label := key
	if mf.Name != "" && mf.Name != key {
		label = key + " (" + mf.Name + ")"
	}
	for _, l := range mf.Links {
		if l.Library != "" {
			fmt.Fprintf(f.io.Err, "  %s links -l%s\n", label, l.Library)
		}
		if l.Search != "" {
			fmt.Fprintf(f.io.Err, "  %s adds search path %s\n", label, l.Search)
		}
	}
	for _, s := range mf.Sources {
		fmt.Fprintf(f.io.Err, "  %s compiles %s\n", label, s.Path)
	}
}

// cached makes sure the cache holds r and that it agrees with the lock.
func (f *fetcher) cached(r module.Require, dir string, missing bool) error {
	key := r.Key()
	if done, ok := f.next.Entries[key]; ok && done.Version == r.Version {
		return nil
	}
	prev, locked := f.lock.Entries[key]
	locked = locked && prev.Version == r.Version && prev.Alias == r.Alias && (prev.Name == "" || prev.Name == r.Name)
	if want := module.RepoURLKey(r); locked && !f.update && prev.URL != "" && want != "" && prev.URL != want {
		return errors.NewErrf("%s %s is now fetched from %s but the lock recorded %s; run `kigumi get -u` to accept the new source", module.DescribeRequire(r), r.Version, want, prev.URL)
	}
	if missing {
		fetchRequest := r
		if r.Revision != nil {
			fetchRequest.Version = r.Revision.Commit.Hex
		}
		rawCommit, err := f.git.Clone(fetchRequest, dir)
		if err != nil {
			return err
		}
		commit := module.TagCommit(rawCommit)
		if r.Revision != nil && commit != r.Revision.Commit.String() {
			return fmt.Errorf("dependency %s: fetched commit differs from resolved revision", r.Name)
		}
		if locked && !f.update && prev.Commit != commit {
			os.RemoveAll(dir)
			return errors.NewErrf("%s %s now points at %s but the lock recorded %s; run `kigumi get -u` to accept the new commit", module.DescribeRequire(r), r.Version, short(commit), short(prev.Commit))
		}
		fmt.Fprintf(f.io.Err, "%s %s: fetched into %s\n", module.DescribeRequire(r), r.Version, dir)
	} else if r.Revision == nil && f.update && locked && isTagVersion(r.Version) {
		remote, err := f.git.RemoteTagCommit(r)
		if err != nil {
			return errors.WrapErrf(err, "%s %s: check the remote tag", module.DescribeRequire(r), r.Version)
		}
		if module.TagCommit(remote) == prev.Commit {
			fmt.Fprintf(f.io.Err, "%s %s: %s (up to date)\n", module.DescribeRequire(r), r.Version, dir)
		} else if newCommit, err := f.git.Refetch(r, dir); err != nil {
			return err
		} else {
			fmt.Fprintf(f.io.Err, "%s %s: moved from %s to %s; refetched into %s\n", module.DescribeRequire(r), r.Version, short(prev.Commit), short(newCommit), dir)
			missing = true
		}
	} else if f.update && locked && r.Revision != nil && prev.Commit == r.Revision.Commit.String() {
		fmt.Fprintf(f.io.Err, "%s %s: %s (up to date)\n", module.DescribeRequire(r), r.Version, dir)
	} else {
		fmt.Fprintf(f.io.Err, "%s %s: %s\n", module.DescribeRequire(r), r.Version, dir)
	}
	if err := module.VerifyRevisionManifest(r, dir); err != nil {
		return err
	}
	hash, err := module.TreeHash(dir)
	if err != nil {
		return errors.WrapErr(err, "hash dependency")
	}
	acceptUpdate := f.update && (missing || r.Revision != nil && prev.Commit != r.Revision.Commit.String())
	if locked && prev.Hash != hash && !acceptUpdate {
		return errors.NewErrf("%s %s in %s does not match the lock; remove that directory and run `kigumi get` again", module.DescribeRequire(r), r.Version, dir)
	}
	commit, err := os.ReadFile(filepath.Join(dir, module.OriginFileName))
	if err != nil {
		return errors.WrapErrf(err, "%s %s: read the origin marker", module.DescribeRequire(r), r.Version)
	}
	f.next.Entries[key] = module.LockEntry{Name: r.Name, Alias: r.Alias, Version: r.Version, Commit: module.TagCommit(strings.TrimSpace(string(commit))), Hash: hash, URL: module.RepoURLKey(r), Revision: r.Revision}
	return nil
}

// isTagVersion reports whether v is a concrete tag request. Commit hashes,
// pseudo-versions and unresolved ranges name no remote tag to move.
func isTagVersion(v string) bool {
	parsed, err := module.ParseRequestVersion(v)
	return err == nil && parsed.Kind == module.RequestVersionTag
}

func short(commit string) string {
	algo, hex, ok := strings.Cut(commit, ":")
	if !ok {
		hex, algo = algo, ""
	}
	if len(hex) > 12 {
		hex = hex[:12] + "…"
	}
	if algo == "" {
		return hex
	}
	return algo + ":" + hex
}
