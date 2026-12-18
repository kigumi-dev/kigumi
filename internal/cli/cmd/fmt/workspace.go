package fmt

import (
	"path/filepath"

	"github.com/spf13/cobra"

	"kigumi/internal/cli/session"
)

func Workspace(cmd *cobra.Command, roots, excluded []string) error {
	opts, err := parseOptions(cmd, roots)
	if err != nil {
		return err
	}
	opts.moduleRoots = true
	opts.excluded = make(map[string]bool, len(excluded))
	for _, path := range excluded {
		opts.excluded[filepath.Clean(path)] = true
		if real, err := filepath.EvalSymlinks(path); err == nil {
			opts.excluded[real] = true
		}
	}
	return run(session.NewIO(cmd), opts)
}
