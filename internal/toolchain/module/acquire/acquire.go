package acquire

import (
	"context"
	"fmt"
	"io"

	"kigumi/internal/lang/diag"
	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/module"
	"kigumi/internal/toolchain/module/vcs"
)

type Options struct {
	Context                  context.Context
	Compiler                 buildconfig.CompilerOptions
	Git                      vcs.Git
	Output                   io.Writer
	Update, Refresh, Offline bool
	Lock                     module.Lock
	Previous                 module.LockState
	ReuseResolution          func(module.Require) bool
	Local                    module.Local
	Kind                     module.LockKind
	Inputs                   string
	Select                   func(module.VersionResolver) (*module.Selection, error)
}

type Result struct {
	State     module.LockState
	Selection *module.Selection
	Manifests map[string]module.ModFile
}

func Run(opts Options) (Result, error) {
	if opts.Context == nil {
		opts.Context = context.Background()
	}
	if opts.Output == nil {
		opts.Output = io.Discard
	}
	opts.Git.Context = opts.Context
	f := fetcher{options: opts, git: opts.Git, update: opts.Update, refresh: opts.Refresh, lock: opts.Lock, local: opts.Local, replaced: map[string]bool{},
		revisions: map[string]module.ResolvedRevision{}, used: map[string]bool{}, ranges: map[string]module.Require{}, requests: map[string]module.Require{}, next: module.Lock{Entries: map[string]module.LockEntry{}}, after: map[string]module.ModFile{}}
	if err := f.fetch(); err != nil {
		return Result{}, err
	}
	if err := f.checkContext(); err != nil {
		return Result{}, err
	}
	state, err := f.lockState(opts.Inputs)
	if err != nil {
		return Result{}, err
	}
	return Result{State: state, Selection: f.selection, Manifests: f.after}, nil
}

func (f *fetcher) log(icon, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if diag.PrettyFor(f.options.Output) {
		fmt.Fprintf(f.options.Output, "%s %s\n", diag.Cyan(icon), msg)
		return
	}
	fmt.Fprintln(f.options.Output, msg)
}

func (f *fetcher) checkContext() error { return f.options.Context.Err() }
func (f *fetcher) checkFetch(r module.Require) error {
	if err := f.checkContext(); err != nil {
		return err
	}
	if f.options.Offline {
		return fmt.Errorf("dependency %s %s is unavailable offline; run get without --offline to acquire its recorded revision", module.DescribeRequire(r), r.Version)
	}
	return nil
}
