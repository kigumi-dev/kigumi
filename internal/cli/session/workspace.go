package session

import (
	"fmt"

	"github.com/spf13/cobra"

	"kigumi/internal/toolchain/workspace"
)

func (s Session) WorkspaceContext(file string) (*workspace.ResolutionContext, error) {
	if s.NoWorkspace {
		return nil, fmt.Errorf("--no-workspace conflicts with workspace selection; remove --no-workspace or use a module command")
	}
	if s.Release {
		return nil, fmt.Errorf("--release cannot use a development workspace; build the module independently without workspace selection")
	}
	return workspace.Read(file, workspace.Options{NoLocal: s.NoLocal || LocalOff()})
}

func ValidateWorkspaceFlags(cmd *cobra.Command) error {
	s := Read(cmd)
	if cmd.Flags().Changed("workspace") && s.WorkspaceFile == "" {
		return fmt.Errorf("--workspace needs a file path; use --workspace path/to/workspace.kg or omit the flag")
	}
	group := false
	for c := cmd; c != nil; c = c.Parent() {
		group = group || c.Name() == "workspace"
	}
	if s.NoWorkspace && (s.WorkspaceFile != "" || group) {
		return fmt.Errorf("--no-workspace conflicts with workspace selection; remove --no-workspace or use a module command")
	}
	if s.WorkspaceFile == "" || group {
		return nil
	}
	if s.Release {
		return fmt.Errorf("--release cannot use a development workspace; remove --workspace to validate the standalone module")
	}
	return fmt.Errorf("%s does not yet support --workspace; use kigumi workspace list --workspace <file> to inspect members", cmd.CommandPath())
}
