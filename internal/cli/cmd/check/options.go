package check

import (
	"github.com/spf13/cobra"

	"kigumi/internal/cli/ops"
	"kigumi/internal/cli/session"
)

type options = ops.CheckOptions

func parseOptions(cmd *cobra.Command, args []string) (options, error) {
	diag, err := session.ReadDiagOptions(cmd)
	if err != nil {
		return options{}, err
	}
	return options{Session: session.Read(cmd), Target: args[0], Diag: diag}, nil
}
