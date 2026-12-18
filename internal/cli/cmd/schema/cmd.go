// Package schema implements `kigumi schema`: the module's declarations with their metadata attributes as JSON,
// the declaration query generators build on.
package schema

import (
	"github.com/spf13/cobra"

	"kigumi/internal/cli/session"
)

func New() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "schema [--attr <pkg.name>] [--catalog] [--ir=false] [--allow-errors] [<module-root>]",
		Short: "List declarations as typed Schema IR JSON, or the std/exp catalog",
		Args:  cobra.MaximumNArgs(1),
		RunE:  session.RunE(parseOptions, run),
	}
	cmd.Flags().String("attr", "", "keep only declarations carrying this attribute")
	cmd.Flags().Bool("allow-errors", false, "print the declarations even when the module has type errors (generators run before their output exists)")
	cmd.Flags().Bool("ir", true, "print versioned typed Schema IR; use --ir=false for the legacy signature-string projection")
	cmd.Flags().Bool("catalog", false, "print the std/exp package catalog as JSON instead of declarations")
	return cmd
}
