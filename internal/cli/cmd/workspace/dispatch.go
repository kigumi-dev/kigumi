package workspace

import (
	"github.com/spf13/cobra"

	"kigumi/internal/cli/cmd/check"
	"kigumi/internal/cli/cmd/test"
	"kigumi/internal/cli/session"
	workspaceconfig "kigumi/internal/toolchain/workspace"
)

func checkCommand() *cobra.Command { return memberCommand(check.New(), check.Workspace) }
func testCommand() *cobra.Command  { return memberCommand(test.New(), test.Workspace) }

func memberCommand(cmd *cobra.Command, run func(*cobra.Command, *workspaceconfig.Resolved, []workspaceconfig.Member) error) *cobra.Command {
	return selectedMemberCommand(cmd, func(cmd *cobra.Command, ctx *workspaceconfig.ResolutionContext, members []workspaceconfig.Member) error {
		resolved, err := ctx.ResolveForBuild(session.CompilerOptions())
		if err != nil {
			return err
		}
		return run(cmd, resolved, members)
	})
}

func selectedMemberCommand(cmd *cobra.Command, run func(*cobra.Command, *workspaceconfig.ResolutionContext, []workspaceconfig.Member) error) *cobra.Command {
	cmd.Use, cmd.Args = cmd.Name(), cobra.NoArgs
	cmd.Short = "Run " + cmd.Name() + " for selected workspace members"
	cmd.Flags().StringArray("member", nil, "limit processing to a declared Member.path; repeat for several members")
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		ctx, err := readContext(cmd)
		if err != nil {
			return err
		}
		paths, _ := cmd.Flags().GetStringArray("member")
		members := ctx.Members
		if len(paths) != 0 {
			members = nil
			seen := map[string]bool{}
			for _, path := range paths {
				member, err := ctx.MemberPath(path)
				if err != nil {
					return err
				}
				if !seen[path] {
					members = append(members, member)
					seen[path] = true
				}
			}
		}
		return run(cmd, ctx, members)
	}
	return cmd
}
