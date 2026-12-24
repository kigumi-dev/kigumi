package ops

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"kigumi/internal/base/errors"
	"kigumi/internal/cli/exit"
	"kigumi/internal/cli/session"
	"kigumi/internal/lang/diag"
	"kigumi/internal/toolchain/module"
	"kigumi/internal/toolchain/module/acquire"
	"kigumi/internal/toolchain/module/vcs"
)

// target is what `kigumi get` operates on: a module root with mod.kg, or a script carrying manifest records.
type target struct {
	dir, script, lockPath string
	manifest              module.ModFile
}

func openTarget(path string, lock bool) (*target, error) {
	st, err := os.Stat(path)
	isDir := err == nil && st.IsDir()
	if !isDir && strings.HasSuffix(path, ".kg") {
		mf, _, err := module.ReadScriptManifest(path)
		if err != nil {
			return nil, errors.WrapErr(err, "read script manifest")
		}
		t := &target{dir: filepath.Dir(path), script: path, manifest: mf}
		if lock || fileExists(path+".lock.kg") || manifestHasRange(mf) {
			t.lockPath = path + ".lock.kg"
		}
		return t, nil
	}
	mf, ok, err := module.ReadModFile(path)
	if err != nil {
		return nil, errors.WrapErr(err, "read manifest")
	}
	if !ok {
		return nil, &exit.ValueError{Err: errors.NewErrf("%s has no %s; run `kigumi mod init` or name a script", path, module.ManifestName)}
	}
	return &target{dir: path, manifest: mf, lockPath: filepath.Join(path, module.LockName)}, nil
}

// AutoFetch runs the normal get flow for a build target: the enclosing module
// root for a module entry, or a script with leading manifest records. A
// manifest-less directory has nothing to resolve. Build calls this before
// loading the module so lock updates and artifact installs finish first.
func AutoFetch(io session.IO, path string, s session.Session) error {
	abs, err := session.CompilerOptions().Abs(path)
	if err != nil {
		return err
	}
	st, err := os.Stat(abs)
	if err != nil {
		return errors.WrapErrf(err, "load build target %s", path)
	}
	var moduleRoot string
	if st.IsDir() {
		if root, ok := findManifestRoot(abs); ok {
			moduleRoot = root
		} else {
			return nil
		}
	} else if strings.HasSuffix(abs, ".kg") {
		if root, ok := findManifestRoot(filepath.Dir(abs)); ok {
			moduleRoot = root
		} else {
			moduleRoot = abs
		}
	} else {
		return nil
	}
	t, err := openTarget(moduleRoot, false)
	if err != nil {
		return err
	}
	warnToolchain(io, t.manifest.Toolchain)
	return t.fetch(io, newGit(io), GetOptions{Session: s, Offline: s.Offline})
}

func findManifestRoot(dir string) (string, bool) {
	return module.FindManifestRoot(dir)
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func manifestHasRange(mf module.ModFile) bool {
	for _, r := range mf.Requires {
		if r.IsRange() {
			return true
		}
	}
	return false
}

// add appends a Require for `path[@version]`, asking the repo for its newest tag when no version is given.
func (t *target) add(io session.IO, git vcs.Git, spec, url, alias string, offline bool) error {
	name, version, _ := strings.Cut(spec, "@")
	var rng *module.VersionRange
	if version != "" {
		var err error
		if rng, err = module.ParseVersionRequest(version); err != nil {
			return &exit.ValueError{Err: err}
		}
	}
	r := module.Require{Name: name, Version: version, URL: url, Alias: alias, Range: rng}
	if _, _, ok := module.RepoOf(r); !ok {
		return &exit.ValueError{Err: errors.NewErrf("cannot derive where %s lives; give --url", name)}
	}
	if r.Version == "" {
		if offline {
			return errors.NewErrf("cannot choose a version for %s with --offline; specify %s@<version>", name, name)
		}
		v, err := git.LatestTag(r)
		if err != nil {
			return err
		}
		r.Version = v
	}
	var err error
	if t.script != "" {
		err = module.AppendScriptRequire(t.script, r)
	} else {
		err = module.AppendRequire(t.dir, r)
	}
	if err != nil {
		return &exit.ValueError{Err: err}
	}
	if diag.PrettyFor(io.Err) {
		fmt.Fprintf(io.Err, "%s %s\n", diag.IconPackage, diag.Green(fmt.Sprintf("added %s %s", module.DescribeRequire(r), r.Version)))
	} else {
		fmt.Fprintf(io.Err, "added %s %s\n", module.DescribeRequire(r), r.Version)
	}
	t.manifest.Requires = append(t.manifest.Requires, r)
	return nil
}

func (t *target) fetch(io session.IO, git vcs.Git, opts GetOptions) error {
	if t.script != "" && len(t.manifest.Requires) > 0 {
		t.lockPath = t.script + ".lock.kg"
	}
	previous := module.EmptyLockState(module.LockKindModule)
	hadLock := false
	if t.lockPath != "" {
		state, err := module.ReadLockStateFile(t.lockPath, module.LockKindModule)
		switch {
		case err == nil:
			previous, hadLock = state, true
		case errors.Is(err, module.ErrLockMissing):
		case module.LockRegenerable(err):
			// An old headerless lock, or one written by a format this build
			// does not know, cannot guide this fetch. It is exactly the file
			// get exists to replace, so start from an empty view and rewrite
			// it after resolving rather than making the user delete it.
			if diag.PrettyFor(io.Err) {
				fmt.Fprintf(io.Err, "%s %s\n", diag.IconWarning, diag.Yellow("replacing unreadable lock "+diag.ShortPath(t.lockPath)))
			} else {
				fmt.Fprintf(io.Err, "replacing unreadable lock %s\n", diag.ShortPath(t.lockPath))
			}
		default:
			return errors.WrapErr(err, "read lock")
		}
	}
	lock := previous.LockView()
	local, err := opts.Session.ReadLocal(t.dir)
	if err != nil {
		return errors.WrapErr(err, "read local overrides")
	}

	initialInputs, err := t.lockInputs(local)
	if err != nil {
		return err
	}
	before := snapshotNative(lock)
	compiler := session.CompilerOptions()
	result, err := acquire.Run(acquire.Options{Compiler: compiler, Git: git, Output: io.Err, Update: opts.Update, Refresh: opts.Refresh, Offline: opts.Offline, Lock: lock, Previous: previous, Local: local, Kind: module.LockKindModule, Inputs: initialInputs, Select: func(resolve module.VersionResolver) (*module.Selection, error) {
		return module.SelectVersionsResolved(compiler, t.manifest, local, resolve)
	}})
	if err != nil {
		return err
	}
	printNativeChanges(io, diffNative(before, result.Manifests), opts.DiffJSON)
	if t.lockPath == "" {
		return nil
	}
	inputs, err := t.lockInputs(local)
	if err != nil {
		return err
	}
	if inputs != initialInputs {
		return errors.NewErrf("dependency inputs changed during get; run `kigumi get` again")
	}
	state := result.State
	if hadLock && len(local.Replaces) > 0 && sameLockRecords(previous, state) {
		return nil
	}
	if err := module.WriteLockStateFile(t.lockPath, state); err != nil {
		return errors.WrapErr(err, "write lock")
	}
	return nil
}

// sameLockRecords compares resolved records, ignoring local-override header inputs.
func sameLockRecords(a, b module.LockState) bool {
	if a.Kind != b.Kind || a.Format != b.Format || a.Resolver != b.Resolver {
		return false
	}
	b.Inputs = a.Inputs
	left, leftErr := module.EncodeLock(a)
	right, rightErr := module.EncodeLock(b)
	return leftErr == nil && rightErr == nil && bytes.Equal(left, right)
}

// lockInputs digests the bytes that made this fetch's selection: the manifest
// as written (the module's mod.kg or the script itself) and, when local
// overrides were read, their declarations. The digest is computed after any
// `get --add` edit, so the header never records stale inputs.
func (t *target) lockInputs(local module.Local) (string, error) {
	manifest := t.script
	if manifest == "" {
		manifest = filepath.Join(t.dir, module.ManifestName)
	}
	src, err := os.ReadFile(manifest)
	if err != nil {
		return "", errors.WrapErr(err, "read manifest bytes")
	}
	var localSrc []byte
	if local.File != "" {
		if localSrc, err = os.ReadFile(local.File); err != nil {
			return "", errors.WrapErr(err, "read local declarations")
		}
	}
	return module.LockInputsDigest(module.LockResolverOrderedV1, [][]byte{src}, localSrc), nil
}
