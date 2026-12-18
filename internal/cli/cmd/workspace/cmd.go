package workspace

import (
	"encoding/json"
	"fmt"
	"path/filepath"

	"github.com/spf13/cobra"

	"kigumi/internal/cli/session"
	workspaceconfig "kigumi/internal/toolchain/workspace"
)

func New() *cobra.Command {
	cmd := &cobra.Command{Use: "workspace", Short: "Inspect an explicitly selected workspace"}
	cmd.PersistentFlags().StringP("chdir", "C", ".", "directory containing workspace.kg")
	list := &cobra.Command{Use: "list", Short: "List and validate workspace members", Args: cobra.NoArgs, RunE: runList}
	list.Flags().Bool("json", false, "print the workspace context and members as JSON")
	cmd.AddCommand(list)
	return cmd
}

func runList(cmd *cobra.Command, _ []string) error {
	s := session.Read(cmd)
	dir, _ := cmd.Flags().GetString("chdir")
	file := s.WorkspaceFile
	if file == "" {
		file = workspaceconfig.FileName
	}
	if !filepath.IsAbs(file) {
		file = filepath.Join(dir, file)
	}
	context, err := s.WorkspaceContext(file)
	if err != nil {
		return err
	}
	jsonOutput, _ := cmd.Flags().GetBool("json")
	if jsonOutput {
		enc := json.NewEncoder(cmd.OutOrStdout())
		enc.SetIndent("", "  ")
		return enc.Encode(context)
	}
	for _, member := range context.Members {
		fmt.Fprintf(cmd.OutOrStdout(), "%s\t%s\n", member.Path, member.Name)
	}
	return nil
}
