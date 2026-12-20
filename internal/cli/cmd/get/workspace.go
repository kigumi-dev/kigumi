package get

import (
	"context"
	"errors"

	"kigumi/internal/cli/session"
	"kigumi/internal/toolchain/module"
	"kigumi/internal/toolchain/module/acquire"
	workspaceconfig "kigumi/internal/toolchain/workspace"
)

type WorkspaceOptions struct{ Update, Refresh, Offline, DiffJSON bool }

func Workspace(ctx context.Context, io session.IO, w *workspaceconfig.ResolutionContext, opts WorkspaceOptions) error {
	writer, err := w.BeginWrite(ctx)
	if err != nil {
		return err
	}
	defer writer.Close()
	state, err := module.ReadLockStateFile(w.LockPath, module.LockKindWorkspace)
	if err != nil && !errors.Is(err, module.ErrLockMissing) {
		if !module.LockRegenerable(err) {
			return err
		}
		state = module.EmptyLockState(module.LockKindWorkspace)
	}
	lock := state.LockView()
	before := snapshotNative(lock)
	result, err := acquire.Run(acquire.Options{Context: ctx, Compiler: session.CompilerOptions(), Git: newGit(io), Output: io.Err, Update: opts.Update, Refresh: opts.Refresh, Offline: opts.Offline, Lock: lock, Kind: module.LockKindWorkspace, Inputs: w.Inputs, Select: func(resolve module.VersionResolver) (*module.Selection, error) {
		return w.Select(session.CompilerOptions(), resolve)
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
