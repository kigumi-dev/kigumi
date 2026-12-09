package test

import (
	"github.com/spf13/cobra"

	"kigumi/internal/base/errors"
	"kigumi/internal/cli/exit"
	"kigumi/internal/cli/session"
	"kigumi/internal/toolchain/driver"
)

type options struct {
	session session.Session
	target  string
	tests   driver.TestRunOptions
}

func parseOptions(cmd *cobra.Command, args []string) (options, error) {
	f := cmd.Flags()
	opts := options{session: session.Read(cmd), target: args[0]}
	opts.tests.RunOptions = driver.RunOptions{NoAccel: session.NoAccel()}
	opts.tests.List, _ = f.GetBool("list")
	opts.tests.Filter, _ = f.GetString("filter")
	opts.tests.PerTestTimeout, _ = f.GetDuration("timeout")
	opts.tests.SuiteTimeout, _ = f.GetDuration("suite-timeout")
	opts.tests.JSON, _ = f.GetBool("json")
	if native, _ := f.GetBool("native"); native {
		target, err := opts.session.Target()
		if err != nil {
			return opts, &exit.ValueError{Err: err}
		}
		opts.tests.Native = &driver.BuildOptions{Target: target, CFlags: session.CFlags(), Env: session.CCEnv()}
	}
	// A negative bound would silently mean "no bound", which is the opposite of what it reads as.
	if opts.tests.PerTestTimeout < 0 || opts.tests.SuiteTimeout < 0 {
		return opts, &exit.ValueError{Err: errors.NewErr("--timeout and --suite-timeout must not be negative")}
	}
	return opts, nil
}
