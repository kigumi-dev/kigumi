package check

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"kigumi/internal/cli/exit"
	"kigumi/internal/cli/session"
	"kigumi/internal/lang/diag"
	"kigumi/internal/toolchain/workspace"
)

func Workspace(cmd *cobra.Command, resolved *workspace.Resolved, members []workspace.Member) error {
	opts, err := parseOptions(cmd, []string{members[0].Directory})
	if err != nil {
		return err
	}
	opts.session.Workspace = resolved
	io := session.NewIO(cmd)
	if opts.diag.Filtering() {
		rep, err := session.NewReport(opts.diag, io.Err)
		if err != nil {
			return err
		}
		for _, member := range members {
			opts.target = member.Directory
			if err := addModuleReport(io, opts, rep); err != nil {
				message := fmt.Sprintf("%s: %v", member.Path, err)
				rep.Text(message + "\n")
				rep.AddMachine(nil, []diag.Diagnostic{{Severity: diag.Error, Msg: message}})
			}
		}
		return finish(io, rep)
	}
	failed := false
	for _, member := range members {
		opts.target = member.Directory
		if err := run(io, opts); err != nil {
			failed = true
			var reported *exit.Error
			if !errors.As(err, &reported) {
				fmt.Fprintf(io.Err, "%s: %v\n", member.Path, err)
			}
		}
	}
	if failed {
		return exit.Code(1)
	}
	return nil
}
