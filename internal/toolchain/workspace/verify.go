package workspace

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/module"
)

func (c *ResolutionContext) verifySelection(o buildconfig.CompilerOptions, state module.LockState, sel *module.Selection) error {
	lock := state.LockView()
	seen := map[string]bool{}
	for _, key := range sel.Names() {
		if sel.Sources[key].Kind == "member" {
			continue
		}
		r := sel.Requires[key]
		e, ok := lock.Entries[key]
		if !ok || e.Name != r.Name || e.Alias != r.Alias || e.Version != r.Version || r.Revision == nil || e.Commit != r.Revision.Commit.String() || e.URL != module.RepoURLKey(r) {
			return fmt.Errorf("workspace lock disagrees with selected dependency %s; run `kigumi workspace get`", key)
		}
		seen[key] = true
		if err := verifyCache(r, sel.Sources[key].Directory, e); err != nil {
			return err
		}
	}
	for key := range lock.Entries {
		if !seen[key] {
			return fmt.Errorf("workspace lock contains unselected dependency %s; run `kigumi workspace get`", key)
		}
	}
	for _, res := range state.Resolutions {
		if !sel.Resolutions[res.ID] {
			return fmt.Errorf("workspace lock contains unused revision evidence for %s; run `kigumi workspace get`", res.Requested)
		}
		revision := lock.Resolutions[res.ID]
		path, err := module.RevisionManifestCache(o, revision)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("workspace revision %s: %w; run `kigumi workspace get`", res.Requested, err)
		}
		if module.LockBytesDigest(data) != res.Manifest {
			return fmt.Errorf("workspace revision %s manifest digest mismatch; remove %s and run `kigumi workspace get`", res.Requested, path)
		}
	}
	usedSources := map[string]bool{}
	for _, res := range state.Resolutions {
		usedSources[res.SourceID] = true
	}
	for _, source := range state.Sources {
		if !usedSources[source.ID] {
			return fmt.Errorf("workspace lock contains unused source %s; run `kigumi workspace get`", source.Identity.Name)
		}
	}
	return nil
}

func verifyCache(r module.Require, dir string, e module.LockEntry) error {
	if !module.CacheReady(dir) {
		return fmt.Errorf("workspace dependency %s is not fetched; run `kigumi workspace get`", r.Key())
	}
	if err := module.CheckCacheTree(dir); err != nil {
		return err
	}
	if err := module.VerifyRevisionManifest(r, dir); err != nil {
		return err
	}
	data, err := os.ReadFile(filepath.Join(dir, module.OriginFileName))
	if err != nil {
		return err
	}
	if module.TagCommit(strings.TrimSpace(string(data))) != e.Commit {
		return fmt.Errorf("workspace dependency %s origin differs from its lock; remove %s and run `kigumi workspace get`", r.Key(), dir)
	}
	hash, err := module.TreeHash(dir)
	if err != nil {
		return err
	}
	if hash != e.Hash {
		return fmt.Errorf("workspace dependency %s does not match its lock; remove %s and run `kigumi workspace get`", r.Key(), dir)
	}
	return nil
}
