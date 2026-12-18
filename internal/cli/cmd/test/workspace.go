package test

import (
	"errors"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"kigumi/internal/cli/exit"
	"kigumi/internal/cli/session"
	"kigumi/internal/toolchain/driver"
	"kigumi/internal/toolchain/workspace"
)

func Workspace(cmd *cobra.Command, resolved *workspace.Resolved, members []workspace.Member) error {
	opts, err := parseOptions(cmd, []string{members[0].Directory})
	if err != nil {
		return err
	}
	opts.session.Workspace = resolved
	io := session.NewIO(cmd)
	failed, matched := false, false
	opts.tests.DeferNoMatch = true
	var deadline time.Time
	if opts.tests.SuiteTimeout > 0 {
		deadline = time.Now().Add(opts.tests.SuiteTimeout)
	}
	for _, member := range members {
		opts.target = member.Directory
		if !deadline.IsZero() {
			opts.tests.SuiteTimeout = time.Until(deadline)
			if opts.tests.SuiteTimeout <= 0 {
				return fmt.Errorf("workspace test suite timeout exceeded before member %s", member.Path)
			}
		}
		err := run(io, opts)
		if errors.Is(err, driver.ErrNoTestsMatch) {
			continue
		}
		matched = true
		if err != nil {
			failed = true
			var reported *exit.Error
			if !errors.As(err, &reported) {
				fmt.Fprintf(io.Err, "%s: %v\n", member.Path, err)
			}
		}
	}
	if !matched && !failed {
		return fmt.Errorf("no test matches --filter %q in the selected workspace members", opts.tests.Filter)
	}
	if failed {
		return exit.Code(1)
	}
	return nil
}
