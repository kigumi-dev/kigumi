package version

import "github.com/spf13/cobra"

type options struct{ json bool }

func parseOptions(cmd *cobra.Command, _ []string) (options, error) {
	value, err := cmd.Flags().GetBool("json")
	return options{json: value}, err
}
