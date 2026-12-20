package fmt

import (
	"github.com/spf13/cobra"

	"kigumi/internal/cli/ops"
)

type options = ops.FormatOptions

func parseOptions(cmd *cobra.Command, args []string) (options, error) {
	write, _ := cmd.Flags().GetBool("write")
	check, _ := cmd.Flags().GetBool("check")
	return ops.NewFormatOptions(args, write, check)
}
