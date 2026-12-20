package vcs

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"kigumi/internal/toolchain/module"
)

func (g Git) requestCommit(dir, subdir string, r module.Require, parsed module.ParsedRequestVersion) (module.CommitID, error) {
	var commit module.CommitID
	var err error
	if parsed.Kind == module.RequestVersionTag {
		ref := "refs/tags/" + module.TagOf(subdir, r.Version)
		var hex string
		hex, err = g.run(dir, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
		if err != nil {
			return commit, revisionError(r, module.ErrRevisionHash, "tag %s does not name a commit", ref)
		}
		commit, err = module.ParseFullCommitHex(hex)
	} else {
		prefix := ""
		if parsed.Kind == module.RequestVersionCommit {
			prefix = parsed.Commit.Hex
		} else if parsed.Kind == module.RequestVersionPseudo {
			prefix = parsed.Pseudo.Rev
		}
		commit, err = g.commitPrefix(dir, prefix)
	}
	if err != nil {
		return module.CommitID{}, err
	}
	refs, err := g.run(dir, "for-each-ref", "--contains="+commit.Hex, "--format=%(refname)", "refs/heads/", "refs/remotes/", "refs/tags/")
	if err != nil {
		return module.CommitID{}, fmt.Errorf("check reachability of %s: %w", commit, err)
	}
	if refs == "" {
		return module.CommitID{}, revisionError(r, module.ErrRevisionSource, "commit %s is not reachable from a branch or tag", commit)
	}
	short, err := g.commitPrefix(dir, commit.Short())
	if err != nil {
		return module.CommitID{}, err
	}
	if short != commit {
		return module.CommitID{}, revisionError(r, module.ErrRevisionAmbiguous, "12-digit revision prefix %s is ambiguous", commit.Short())
	}
	return commit, nil
}

func (g Git) commitPrefix(dir, prefix string) (module.CommitID, error) {
	objects, err := g.run(dir, "rev-parse", "--disambiguate="+prefix)
	if err != nil {
		return module.CommitID{}, fmt.Errorf("resolve commit prefix %s: %w", prefix, err)
	}
	var candidates []module.CommitID
	for _, hex := range strings.Fields(objects) {
		kind, err := g.run(dir, "cat-file", "-t", hex)
		if err != nil {
			return module.CommitID{}, fmt.Errorf("read revision object %s: %w", hex, err)
		}
		if kind != "commit" {
			continue
		}
		commit, err := module.ParseFullCommitHex(hex)
		if err != nil {
			return module.CommitID{}, err
		}
		candidates = append(candidates, commit)
	}
	return module.MatchCommitPrefix(prefix, candidates)
}

func (g Git) commitTime(dir string, commit module.CommitID) (time.Time, error) {
	seconds, err := g.run(dir, "show", "-s", "--format=%ct", commit.Hex)
	if err != nil {
		return time.Time{}, fmt.Errorf("read committer time for %s: %w", commit, err)
	}
	n, err := strconv.ParseInt(seconds, 10, 64)
	if err != nil {
		return time.Time{}, &module.RevisionError{Code: module.ErrRevisionPseudoTime, Field: "committer time", Value: seconds, Err: err}
	}
	when := time.Unix(n, 0).UTC()
	if when.Year() < 1 || when.Year() > 9999 {
		return time.Time{}, &module.RevisionError{Code: module.ErrRevisionPseudoTime, Field: "committer time", Value: seconds,
			Err: fmt.Errorf("year %d is outside 1-9999", when.Year())}
	}
	return when, nil
}
