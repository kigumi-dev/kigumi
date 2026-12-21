// Package toolchain implements explicit inspection, update and switching of the Kigumi compiler toolchain.
package toolchain

import (
	"os"
	"path/filepath"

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

type options struct {
	selector  string
	offline   bool
	cwd       string
	workspace string
}

func parseOptions(cmd *cobra.Command, args []string) (options, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return options{}, err
	}
	chdir, _ := cmd.Flags().GetString("chdir")
	if chdir != "" {
		if filepath.IsAbs(chdir) {
			cwd = filepath.Clean(chdir)
		} else {
			cwd = filepath.Join(cwd, chdir)
		}
	}
	offline, _ := cmd.Flags().GetBool("offline")
	workspace, _ := cmd.Flags().GetString("workspace")
	if workspace != "" && !filepath.IsAbs(workspace) {
		workspace = filepath.Join(cwd, workspace)
	}
	opts := options{offline: offline, cwd: cwd, workspace: workspace}
	if len(args) > 0 {
		opts.selector = args[0]
	}
	return opts, nil
}
