package ops

import (
	"context"
	"errors"
	"os"
	"strings"

	"kigumi/internal/cli/session"
	"kigumi/internal/toolchain/module"
	"kigumi/internal/toolchain/module/acquire"
	"kigumi/internal/toolchain/module/vcs"
	workspaceconfig "kigumi/internal/toolchain/workspace"
)

// GitEnv is the process environment plus GIT_ALLOW_PROTOCOL narrowed from the
// user's setting, for git subprocesses run by CLI commands.
func GitEnv() []string {
	user, set := os.LookupEnv("GIT_ALLOW_PROTOCOL")
	return append(os.Environ(), "GIT_ALLOW_PROTOCOL="+vcs.Protocols(user, set))
}

func newGit(io session.IO) vcs.Git {
	return vcs.Git{
		Look:   session.CompilerOptions().LookTool,
		Env:    GitEnv(),
		Stderr: io.Err,
		Log:    io.Err,
	}
}

type GetOptions struct {
	Session  session.Session
	Target   string
	Add      string
	URL      string
	Alias    string
	Update   bool
	Refresh  bool
	Lock     bool
	DiffJSON bool
	Offline  bool
}

func RunGet(io session.IO, opts GetOptions) error {
	t, err := openTarget(opts.Target, opts.Lock)
	if err != nil {
		return err
	}
	warnToolchain(io, t.manifest.Toolchain)
	git := newGit(io)
	if opts.Add != "" {
		if err := t.add(io, git, opts.Add, opts.URL, opts.Alias, opts.Offline); err != nil {
			return err
		}
	}
	if err := t.fetch(io, git, opts); err != nil {
		// Roll back the add so a failed fetch leaves no orphaned Require; scripts have no removal helper yet.
		if opts.Add != "" && t.script == "" {
			name, _, _ := strings.Cut(opts.Add, "@")
			key := name
			if opts.Alias != "" {
				key = opts.Alias
			}
			module.RemoveRequires(t.dir, map[string]bool{key: true})
		}
		return err
	}
	return nil
}

type WorkspaceGetOptions struct{ Update, Refresh, Offline, DiffJSON bool }

func WorkspaceGet(ctx context.Context, io session.IO, w *workspaceconfig.ResolutionContext, opts WorkspaceGetOptions) error {
	warnToolchain(io, w.Toolchain)
	writer, err := w.BeginWrite(ctx)
	if err != nil {
		return err
	}
	defer writer.Close()
	state, err := module.ReadLockStateFile(w.LockPath, module.LockKindWorkspace)
	if err != nil {
		if !errors.Is(err, module.ErrLockMissing) && !module.LockRegenerable(err) {
			return err
		}
		state = module.EmptyLockState(module.LockKindWorkspace)
	}
	lock := state.LockView()
	before := snapshotNative(lock)
	compiler := session.CompilerOptions()
	result, err := acquire.Run(acquire.Options{Context: ctx, Compiler: compiler, Git: newGit(io), Output: io.Err, Update: opts.Update, Refresh: opts.Refresh, Offline: opts.Offline, Lock: lock, Previous: state, Kind: module.LockKindWorkspace, Inputs: w.Inputs, Select: func(resolve module.VersionResolver) (*module.Selection, error) {
		return w.Select(compiler, resolve)
	}})
	if err != nil {
		return err
	}
	if err := writer.Save(result.State); err != nil {
		return err
	}
	printNativeChanges(io, diffNative(before, result.Manifests), opts.DiffJSON)
	return nil
}
