package mod

import (
	stderrors "errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"kigumi/internal/base/errors"
	"kigumi/internal/cli/exit"
	"kigumi/internal/cli/session"
	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/driver"
	"kigumi/internal/toolchain/module"
)

// runTidy drops Requires (and their Replace records) nothing imports. It never adds a Require, and it never locks: when the removal changes a selected version it lists the change and stops unless --update, leaving the new entry to `get`, which also shows the native diff.
func runTidy(io session.IO, opts options) error {
	mf, ok, err := module.ReadModFile(opts.root)
	if err != nil {
		return errors.WrapErr(err, "read manifest")
	}
	if !ok {
		return &exit.ValueError{Err: errors.NewErrf("%s has no %s", opts.root, module.ManifestName)}
	}
	m, err := driver.LoadModule(opts.root, driver.LoadOptions{Test: true, NoDeps: true, NoLocal: opts.session.NoLocal || session.LocalOff(), Compiler: session.CompilerOptions()})
	if err != nil {
		return errors.WrapErr(err, "load module")
	}
	used := m.ImportedModules(mf)
	unused := map[string]bool{}
	var unusedList []module.Require
	for _, r := range mf.Requires {
		if !used[r.Key()] {
			unused[r.Key()] = true
			unusedList = append(unusedList, r)
		}
	}
	if len(unused) == 0 {
		fmt.Fprintln(io.Err, "nothing to remove")
		return nil
	}
	state, err := module.ReadLockState(opts.root, module.LockKindModule)
	hadLock := true
	if stderrors.Is(err, module.ErrLockMissing) {
		state, hadLock = module.EmptyLockState(module.LockKindModule), false
	} else if err != nil {
		return errors.WrapErr(err, "read lock")
	}
	lock := state.LockView()
	local, err := opts.session.ReadLocal(opts.root)
	if err != nil {
		return errors.WrapErr(err, "read local overrides")
	}
	if local, err = local.WithVendor(opts.root); err != nil {
		return errors.WrapErr(err, "read vendor tree")
	}
	kept := mf
	kept.Requires = nil
	for _, r := range mf.Requires {
		if !unused[r.Key()] {
			kept.Requires = append(kept.Requires, r)
		}
	}
	// A plain-name Replace applies to every alias of that name; only drop it
	// once no kept Require shares the real name.
	removeLocal := map[string]bool{}
	for key := range unused {
		removeLocal[key] = true
	}
	for _, r := range unusedList {
		if !slices.ContainsFunc(kept.Requires, func(have module.Require) bool { return have.Name == r.Name }) {
			removeLocal[r.Name] = true
		}
	}
	for key := range removeLocal {
		delete(local.Replaces, key)
	}
	// Compare against the lock before dropping the removed Requires' own entries:
	// a Require that only sets a version floor changes the selection when it goes,
	// and that must be visible as a change rather than hidden by the deletion.
	pruned, changes, err := module.PruneLock(session.CompilerOptions(), kept, local, lock)
	var missing *module.MissingError
	switch {
	case stderrors.As(err, &missing):
		// A failing selection may only be relevant when a selected module still
		// depends on one of the Requires being removed. Removing a leaf cannot
		// lower another module's selection, so tidy may drop it without a fetch.
		risky := tidyDependencyUses(session.CompilerOptions(), local, lock, unused)
		fmt.Fprintf(io.Err, "%s; the lock cannot be checked against the new selection\n", err)
		if risky && !opts.update {
			fmt.Fprintln(io.Err, "nothing was changed; fetch the dependency, or rerun with --update to accept")
			return exit.Code(1)
		}
		for name := range unused {
			delete(lock.Entries, name)
		}
	case err != nil:
		return errors.WrapErr(err, "reselect versions")
	default:
		lock = pruned
	}
	if len(changes) > 0 {
		for _, c := range changes {
			fmt.Fprintf(io.Err, "selection changes: %s\n", c)
		}
		if !opts.update {
			fmt.Fprintln(io.Err, "nothing was changed; rerun with --update to accept, then run `kigumi get` to lock the new versions")
			return exit.Code(1)
		}
	}
	if err := module.RemoveRequires(opts.root, unused); err != nil {
		return errors.WrapErr(err, "edit manifest")
	}
	if err := module.RemoveLocalReplaces(opts.root, removeLocal); err != nil {
		return errors.WrapErr(err, "edit local overrides")
	}
	if !hadLock && len(lock.Entries) == 0 {
		// Tidy never creates a lock; there was none and nothing is left to record.
	} else {
		inputs, err := tidyInputs(opts.root, local.File)
		if err != nil {
			return err
		}
		state = module.RetainLockState(state, lock, inputs)
		if err := module.WriteLockState(opts.root, state); err != nil {
			return errors.WrapErr(err, "write lock")
		}
	}
	for name := range unused {
		fmt.Fprintf(io.Err, "removed %s\n", name)
	}
	return nil
}

// tidyInputs digests the manifest and local declarations as they stand after
// tidy's edits, so the rewritten lock never records pre-edit inputs.
func tidyInputs(root, localPath string) (string, error) {
	src, err := os.ReadFile(filepath.Join(root, module.ManifestName))
	if err != nil {
		return "", errors.WrapErr(err, "read manifest bytes")
	}
	var localSrc []byte
	if localPath != "" {
		if localSrc, err = os.ReadFile(localPath); err != nil {
			return "", errors.WrapErr(err, "read local declarations")
		}
	}
	return module.LockInputsDigest(module.LockResolverOrderedV1, [][]byte{src}, localSrc), nil
}

// tidyDependencyUses reports whether a selected, kept dependency manifest
// still names a Require that tidy is about to remove. The lock itself does not
// encode dependency edges, so read the cached manifests without fetching.
func tidyDependencyUses(o buildconfig.CompilerOptions, local module.Local, lock module.Lock, unused map[string]bool) bool {
	for key, entry := range lock.Entries {
		if unused[key] {
			continue
		}
		dir, missing, err := module.DepDir(o, local, entry.Require(), true)
		if err != nil || missing {
			continue
		}
		mf, ok, err := module.ReadModFile(dir)
		if err != nil || !ok {
			continue
		}
		for _, sub := range mf.Requires {
			if unused[sub.Key()] {
				return true
			}
		}
	}
	return false
}
