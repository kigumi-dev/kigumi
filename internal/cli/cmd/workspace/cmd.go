package workspace

import (
	"github.com/spf13/cobra"

	"kigumi/internal/cli/cmd/check"
	"kigumi/internal/cli/cmd/fmt"
	"kigumi/internal/cli/cmd/test"
	"kigumi/internal/cli/session"
)

func New() *cobra.Command {
	cmd := &cobra.Command{Use: "workspace", Short: "Manage an explicitly selected development workspace"}
	cmd.PersistentFlags().StringP("chdir", "C", ".", "directory containing workspace.kg")

	list := &cobra.Command{Use: "list", Short: "List and validate workspace members", Args: cobra.NoArgs, RunE: session.RunE(parseOptions, run)}
	list.Flags().Bool("json", false, "print the workspace context and members as JSON")

	get := &cobra.Command{Use: "get", Short: "Resolve all members and atomically write workspace.lock.kg", Args: cobra.NoArgs, RunE: session.RunE(parseOptions, run)}
	get.Flags().BoolP("update", "u", false, "accept moved tags and updated range selections")
	get.Flags().Bool("refresh-revisions", false, "recompute canonical versions for recorded commit hash requests")
	get.Flags().Bool("diff-json", false, "print the native declaration changes as JSON")

	verify := &cobra.Command{Use: "verify", Short: "Verify the shared lock and cached external dependencies", Args: cobra.NoArgs, RunE: session.RunE(parseOptions, run)}

	graph := &cobra.Command{Use: "graph", Short: "Show shared selections and each member's reachable dependencies", Args: cobra.NoArgs, RunE: session.RunE(parseOptions, run)}
	graph.Flags().Bool("json", false, "print selected sources and declared dependency edges as JSON")

	release := &cobra.Command{Use: "release", Short: "Validate an immutable publication candidate without publishing", Args: cobra.NoArgs, RunE: session.RunE(parseOptions, run)}
	release.Flags().Bool("plan", false, "validate the candidate and write evidence; never publish")
	release.Flags().String("candidate", "", "full commit object ID of the candidate")
	release.Flags().StringArray("tag", nil, "planned Member.path=version; repeat for each public module")
	release.Flags().String("output", "", "new evidence directory outside the candidate repository")
	release.Flags().Bool("json", false, "print the complete validation report as JSON")

	cmd.AddCommand(list, get, verify, graph, memberCommand(check.New()), memberCommand(test.New()), memberCommand(fmt.New()), release)
	return cmd
}

func memberCommand(cmd *cobra.Command) *cobra.Command {
	cmd.Use, cmd.Args = cmd.Name(), cobra.NoArgs
	cmd.Short = "Run " + cmd.Name() + " for selected workspace members"
	cmd.Flags().StringArray("member", nil, "limit processing to a declared Member.path; repeat for several members")
	cmd.RunE = session.RunE(parseOptions, run)
	return cmd
}
