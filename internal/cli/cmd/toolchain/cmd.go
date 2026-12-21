// Package toolchain implements explicit inspection, update and switching of the Kigumi compiler toolchain.
package toolchain

import (
	"github.com/spf13/cobra"

	"kigumi/internal/cli/session"
)

func New() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "toolchain",
		Short: "Inspect, update, and switch the Kigumi compiler toolchain",
	}
	cmd.PersistentFlags().StringP("chdir", "C", ".", "directory whose manifest to inspect when updating")

	list := &cobra.Command{
		Use:   "list",
		Short: "List installed Kigumi toolchains",
		Args:  cobra.NoArgs,
		RunE:  session.RunE(parseOptions, runList),
	}
	update := &cobra.Command{
		Use:   "update [<selector>]",
		Short: "Install the newest matching Kigumi toolchain and select it",
		Args:  cobra.MaximumNArgs(1),
		RunE:  session.RunE(parseOptions, runUpdate),
	}
	switchCmd := &cobra.Command{
		Use:     "switch <selector>",
		Aliases: []string{"use"},
		Short:   "Switch to a Kigumi toolchain (release, latest, dev, tag, commit, local, auto)",
		Args:    cobra.ExactArgs(1),
		RunE:    session.RunE(parseOptions, runSwitch),
	}
	cmd.AddCommand(list, update, switchCmd)
	return cmd
}
