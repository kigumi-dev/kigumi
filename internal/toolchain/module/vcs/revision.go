package vcs

import (
	"fmt"
	"os"
	"path/filepath"

	"kigumi/internal/toolchain/module"
)

// ResolveRevision verifies a remote request against complete Git history and its module manifest.
func (g Git) ResolveRevision(r module.Require) (module.ResolvedRevision, error) {
	url, subdir, _ := module.RepoOf(r)
	if err := checkRequire(r, url); err != nil {
		return module.ResolvedRevision{}, err
	}
	url, transportErr := g.transportURL(url)
	if transportErr != nil {
		return module.ResolvedRevision{}, transportErr
	}
	request, err := module.NewRevisionRequest(r)
	if err != nil {
		return module.ResolvedRevision{}, err
	}
	dir, err := os.MkdirTemp("", "kigumi-revision-")
	if err != nil {
		return module.ResolvedRevision{}, err
	}
	defer os.RemoveAll(dir)
	if _, err := g.run("", "clone", "--quiet", "--no-checkout", "--", url, dir); err != nil {
		return module.ResolvedRevision{}, fmt.Errorf("fetch revision history for %s: %w", r.Name, err)
	}
	return g.resolveRevisionIn(dir, subdir, r, request)
}

func (g Git) resolveRevisionIn(dir, subdir string, r module.Require, request module.RevisionRequest) (module.ResolvedRevision, error) {
	shallow, err := g.run(dir, "rev-parse", "--is-shallow-repository")
	if err != nil {
		return module.ResolvedRevision{}, fmt.Errorf("check revision history for %s: %w", r.Name, err)
	}
	if shallow != "false" {
		return module.ResolvedRevision{}, revisionError(r, module.ErrRevisionSource, "complete revision history is required")
	}
	parsed, err := module.ParseRequestVersion(r.Version)
	if err != nil {
		return module.ResolvedRevision{}, err
	}
	if parsed.Kind == module.RequestVersionPseudo && parsed.Pseudo.Build != "" {
		return module.ResolvedRevision{}, revisionError(r, module.ErrRevisionSyntax, "pseudo-versions cannot carry build metadata")
	}
	commit, err := g.requestCommit(dir, subdir, r, parsed)
	if err != nil {
		return module.ResolvedRevision{}, err
	}
	when, err := g.commitTime(dir, commit)
	if err != nil {
		return module.ResolvedRevision{}, err
	}
	revision := module.ResolvedRevision{Request: request, Commit: commit, Time: when, Origin: module.RevisionTag}
	tags, err := g.revisionTags(dir, r.Name, subdir, commit.Hex)
	if err != nil {
		return module.ResolvedRevision{}, err
	}
	if err := canonicalRevision(&revision, parsed, tags); err != nil {
		return module.ResolvedRevision{}, err
	}
	if err := revision.Validate(); err != nil {
		return module.ResolvedRevision{}, err
	}
	if _, err := g.run(dir, "checkout", "--quiet", "--detach", commit.Hex); err != nil {
		return module.ResolvedRevision{}, fmt.Errorf("checkout revision %s: %w", commit, err)
	}
	revision.ManifestData, err = revisionManifest(dir, subdir, r)
	if err != nil {
		return module.ResolvedRevision{}, err
	}
	revision.Manifest = module.LockBytesDigest(revision.ManifestData)
	return revision, nil
}

func revisionManifest(dir, subdir string, r module.Require) ([]byte, error) {
	source, err := confinedSubdir(dir, subdir, r)
	if err != nil {
		return nil, err
	}
	if err := os.RemoveAll(filepath.Join(dir, ".git")); err != nil {
		return nil, err
	}
	if err := dropNestedModules(source); err != nil {
		return nil, err
	}
	if err := module.CheckCacheTree(source); err != nil {
		return nil, err
	}
	mf, ok, err := module.ReadModFile(source)
	if err != nil {
		if module.LegacyManifestError(err) {
			return nil, fmt.Errorf("%w; update the dependency revision to a commit or tag whose mod.kg has a Toolchain record", err)
		}
		return nil, err
	}
	if !ok || mf.Name != r.Name {
		return nil, revisionError(r, module.ErrRevisionSource, "mod.kg must declare Module { name: %q }", r.Name)
	}
	manifest, err := os.ReadFile(filepath.Join(source, module.ManifestName))
	if err != nil {
		return nil, err
	}
	return manifest, nil
}

func revisionError(r module.Require, code module.RevisionErrorCode, format string, args ...any) error {
	return &module.RevisionError{Code: code, Field: "revision", Value: r.Version,
		Err: fmt.Errorf("%s: %s", r.Name, fmt.Sprintf(format, args...))}
}
