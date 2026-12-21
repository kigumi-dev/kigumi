package session

import (
	"fmt"
	"path/filepath"

	"github.com/spf13/cobra"

	"kigumi/internal/toolchain/workspace"
)

func workspaceMemberPrefix(ws *workspace.Resolved, root string) string {
	if ws == nil || ws.Context == nil {
		return ""
	}
	abs, err := CompilerOptions().Abs(root)
	if err != nil {
		abs = filepath.Clean(root)
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	}
	for _, m := range ws.Context.Members {
		if m.Directory == abs {
			if m.Path == "." {
				return ""
			}
			return m.Path
		}
	}
	return ""
}

func (s Session) WorkspaceContext(file string) (*workspace.ResolutionContext, error) {
	if s.NoWorkspace {
		return nil, fmt.Errorf("--no-workspace conflicts with workspace selection; remove --no-workspace or use a module command")
	}
	if s.Release {
		return nil, fmt.Errorf("--release cannot use a development workspace; build the module independently without workspace selection")
	}
	return workspace.Read(file, workspace.Options{NoLocal: s.NoLocal || LocalOff(), Compiler: CompilerOptions()})
}

func ValidateWorkspaceFlags(cmd *cobra.Command) error {
	s := Read(cmd)
	if cmd.Flags().Changed("workspace") && s.WorkspaceFile == "" {
		return fmt.Errorf("--workspace needs a file path; use --workspace path/to/workspace.kg or omit the flag")
	}
	group := false
	toolchainGroup := false
	for c := cmd; c != nil; c = c.Parent() {
		group = group || c.Name() == "workspace"
		toolchainGroup = toolchainGroup || c.Name() == "toolchain"
	}
	if s.NoWorkspace && (s.WorkspaceFile != "" || group) {
		return fmt.Errorf("--no-workspace conflicts with workspace selection; remove --no-workspace or use a module command")
	}
	if !group && s.WorkspaceMember != "" && s.WorkspaceFile == "" {
		return fmt.Errorf("--member requires --workspace <file>; omit --member for an independent module command")
	}
	if s.WorkspaceFile == "" || group || toolchainGroup {
		return nil
	}
	if s.Release {
		return fmt.Errorf("--release cannot use a development workspace; remove --workspace to validate the standalone module")
	}
	if cmd.Name() == "run" || cmd.Name() == "build" {
		if s.WorkspaceMember == "" {
			return fmt.Errorf("--workspace %s requires --member <Member.path>; choose a member with `kigumi workspace list`", cmd.Name())
		}
		return nil
	}
	return fmt.Errorf("%s does not support --workspace; use the corresponding `kigumi workspace` command, or `kigumi workspace list` to inspect members", cmd.CommandPath())
}
