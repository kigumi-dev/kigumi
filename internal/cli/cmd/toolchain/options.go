package toolchain

import (
	"path/filepath"

	"github.com/spf13/cobra"

	"kigumi/internal/cli/session"
)

type options struct {
	selector  string
	offline   bool
	cwd       string
	workspace string
}

func parseOptions(cmd *cobra.Command, args []string) (options, error) {
	cwd, err := session.CompilerOptions().Abs(".")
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
