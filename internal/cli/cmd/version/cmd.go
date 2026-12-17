// Package version implements `kigumi version`: the build's commit, commit time and compatibility version.
package version

import (
	"github.com/spf13/cobra"

	"kigumi/internal/cli/session"
)

func New() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "version",
		Short: "Print the build's commit, commit time and compatibility version",
		Args:  cobra.NoArgs,
		RunE:  session.RunE(parseOptions, run),
	}
	cmd.Flags().Bool("json", false, "print one JSON object")
	return cmd
}
