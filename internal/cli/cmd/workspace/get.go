package workspace

import (
	"github.com/spf13/cobra"

	"kigumi/internal/cli/cmd/get"
	"kigumi/internal/cli/session"
)

func getCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "get", Short: "Resolve all members and atomically write workspace.lock.kg", Args: cobra.NoArgs, RunE: runGet}
	cmd.Flags().BoolP("update", "u", false, "accept moved tags and updated range selections")
	cmd.Flags().Bool("refresh-revisions", false, "recompute canonical versions for recorded commit hash requests")
	cmd.Flags().Bool("diff-json", false, "print the native declaration changes as JSON")
	return cmd
}

func runGet(cmd *cobra.Command, _ []string) error {
	ctx, err := readContext(cmd)
	if err != nil {
		return err
	}
	f := cmd.Flags()
	update, _ := f.GetBool("update")
	refresh, _ := f.GetBool("refresh-revisions")
	offline, _ := f.GetBool("offline")
	diff, _ := f.GetBool("diff-json")
	return get.Workspace(cmd.Context(), session.IO{Out: cmd.OutOrStdout(), Err: cmd.ErrOrStderr()}, ctx, get.WorkspaceOptions{Update: update, Refresh: refresh, Offline: offline, DiffJSON: diff})
}
