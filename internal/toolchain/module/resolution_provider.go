package module

import (
	"fmt"
	"os"
	"path/filepath"
)

type SourceMismatchError struct{ Name, Requested, Locked string }

func (e *SourceMismatchError) Error() string {
	return fmt.Sprintf("dependency %s is fetched from %s but the lock recorded %s as its locked source; run `kigumi get -u` to accept the new source", e.Name, e.Requested, e.Locked)
}

func CheckLockedSource(lock Lock, r Require) error {
	if entry, ok := lock.Entries[r.Key()]; ok && entry.Name == r.Name && entry.URL != "" && RepoURLKey(r) != "" && entry.URL != RepoURLKey(r) {
		return &SourceMismatchError{Name: DescribeRequire(r), Requested: RepoURLKey(r), Locked: entry.URL}
	}
	return nil
}

type MissingResolutionError struct{ Require Require }

func (e *MissingResolutionError) Error() string {
	return fmt.Sprintf("dependency %s %s has no recorded revision; run `kigumi get`", DescribeRequire(e.Require), e.Require.Version)
}

// lockMissingRevisionError marks a revision a complete lock does not contain;
// selection may discard it when a higher version supersedes the request.
type lockMissingRevisionError struct{ Require Require }

func (e *lockMissingRevisionError) Error() string {
	return (&MissingResolutionError{Require: e.Require}).Error()
}

func ResolutionKey(r Require) string {
	_, subdir, _ := RepoOf(r)
	source := SourceIdentity{Name: r.Name, URL: RepoURLKey(r), Subdir: subdir}
	return LockResolutionID(LockSourceID(source), r.Version)
}

func WithResolvedRevision(r Require, revision ResolvedRevision) Require {
	r.Version = revision.Version.String()
	r.Revision = &revision
	return r
}

func VerifyRevisionManifest(r Require, dir string) error {
	if r.Revision == nil || r.Revision.Manifest == "" {
		return nil
	}
	src, err := os.ReadFile(filepath.Join(dir, ManifestName))
	if err != nil {
		return err
	}
	if LockBytesDigest(src) != r.Revision.Manifest {
		return fmt.Errorf("dependency %s %s: cached manifest differs from its recorded revision; remove the cache entry and run `kigumi get`", DescribeRequire(r), r.Version)
	}
	return nil
}

func LockResolver(lock Lock) VersionResolver {
	return func(r Require) (Require, error) {
		if err := CheckLockedSource(lock, r); err != nil {
			return Require{}, err
		}
		if r.IsRange() {
			e, ok := lock.Entries[r.Key()]
			if !ok || e.Name != "" && e.Name != r.Name || e.Alias != r.Alias {
				return Require{}, fmt.Errorf("no locked version for %s; run `kigumi get`", DescribeRequire(r))
			}
			if !RangeAcceptsRevision(r.Range, e.Version, e.Revision) {
				return Require{}, fmt.Errorf("locked version %s no longer satisfies %s; run `kigumi get`", e.Version, r.Version)
			}
			if e.Revision != nil {
				return WithResolvedRevision(r, *e.Revision), nil
			}
			return r.WithVersion(e.Version), nil
		}
		if revision, ok := lock.Resolutions[ResolutionKey(r)]; ok {
			return WithResolvedRevision(r, revision), nil
		}
		if lock.Complete || IsCommitHash(r.Version) {
			return Require{}, &lockMissingRevisionError{Require: r}
		}
		return r, nil
	}
}
