package ops

import (
	stderrors "errors"
	"fmt"
	"time"

	baseerrors "kigumi/internal/base/errors"
	"kigumi/internal/cli/exit"
	"kigumi/internal/cli/session"
	"kigumi/internal/toolchain/driver"
	"kigumi/internal/toolchain/workspace"
)

type TestOptions struct {
	Session session.Session
	Target  string
	Tests   driver.TestRunOptions
}

type TestFlagValues struct {
	List           bool
	Filter         string
	PerTestTimeout time.Duration
	SuiteTimeout   time.Duration
	JSON           bool
	Native         bool
}

func NewTestOptions(s session.Session, target string, f TestFlagValues) (TestOptions, error) {
	opts := TestOptions{Session: s, Target: target}
	opts.Tests.RunOptions = driver.RunOptions{NoAccel: session.NoAccel()}
	opts.Tests.List = f.List
	opts.Tests.Filter = f.Filter
	opts.Tests.PerTestTimeout = f.PerTestTimeout
	opts.Tests.SuiteTimeout = f.SuiteTimeout
	opts.Tests.JSON = f.JSON
	if f.Native {
		tgt, err := opts.Session.Target()
		if err != nil {
			return opts, &exit.ValueError{Err: err}
		}
		opts.Tests.Native = &driver.BuildOptions{Target: tgt, CFlags: session.CFlags(), Env: session.CCEnv()}
	}
	// A negative bound would silently mean "no bound", which is the opposite of what it reads as.
	if opts.Tests.PerTestTimeout < 0 || opts.Tests.SuiteTimeout < 0 {
		return opts, &exit.ValueError{Err: baseerrors.NewErr("--timeout and --suite-timeout must not be negative")}
	}
	return opts, nil
}

func RunTest(io session.IO, opts TestOptions) error {
	m, err := opts.Session.Load(opts.Target, true, io.Err)
	if err != nil {
		return err
	}
	opts.Tests.Stdin = io.In
	code, err := driver.RunTestsReportingWith(m, opts.Tests, io.Out, io.Err)
	if err != nil {
		return baseerrors.WrapErr(err, "run tests")
	}
	if code != 0 {
		return exit.Code(code)
	}
	return nil
}

func TestWorkspace(io session.IO, opts TestOptions, resolved *workspace.Resolved, members []workspace.Member) error {
	opts.Session.Workspace = resolved
	failed, matched := false, false
	opts.Tests.DeferNoMatch = true
	var deadline time.Time
	if opts.Tests.SuiteTimeout > 0 {
		deadline = time.Now().Add(opts.Tests.SuiteTimeout)
	}
	for _, member := range members {
		opts.Target = member.Directory
		if !deadline.IsZero() {
			opts.Tests.SuiteTimeout = time.Until(deadline)
			if opts.Tests.SuiteTimeout <= 0 {
				return fmt.Errorf("workspace test suite timeout exceeded before member %s", member.Path)
			}
		}
		err := RunTest(io, opts)
		if stderrors.Is(err, driver.ErrNoTestsMatch) {
			continue
		}
		matched = true
		if err != nil {
			failed = true
			var reported *exit.Error
			if !stderrors.As(err, &reported) {
				exit.PrintError(io.Err, baseerrors.WrapErrf(err, "%s", member.Path), false)
			}
		}
	}
	if !matched && !failed {
		return fmt.Errorf("no test matches --filter %q in the selected workspace members", opts.Tests.Filter)
	}
	if failed {
		return exit.Code(1)
	}
	return nil
}
