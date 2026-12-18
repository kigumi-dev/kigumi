package workspace

import (
	"github.com/spf13/cobra"

	"kigumi/internal/cli/cmd/fmt"
	workspaceconfig "kigumi/internal/toolchain/workspace"
)

func fmtCommand() *cobra.Command {
	return selectedMemberCommand(fmt.New(), func(cmd *cobra.Command, ctx *workspaceconfig.ResolutionContext, members []workspaceconfig.Member) error {
		roots := make([]string, 0, len(members))
		for _, member := range members {
			roots = append(roots, member.Directory)
		}
		return fmt.Workspace(cmd, roots, []string{ctx.File, ctx.LockPath})
	})
}
