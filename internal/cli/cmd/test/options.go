package test

import (
	"github.com/spf13/cobra"

	"kigumi/internal/cli/ops"
	"kigumi/internal/cli/session"
)

type options = ops.TestOptions

func parseOptions(cmd *cobra.Command, args []string) (options, error) {
	f := cmd.Flags()
	var flags ops.TestFlagValues
	flags.List, _ = f.GetBool("list")
	flags.Filter, _ = f.GetString("filter")
	flags.PerTestTimeout, _ = f.GetDuration("timeout")
	flags.SuiteTimeout, _ = f.GetDuration("suite-timeout")
	flags.JSON, _ = f.GetBool("json")
	flags.Native, _ = f.GetBool("native")
	return ops.NewTestOptions(session.Read(cmd), args[0], flags)
}
