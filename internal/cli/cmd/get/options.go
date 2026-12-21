package get

import (
	"os"
	"strings"

	"github.com/spf13/cobra"

	"kigumi/internal/base/errors"
	"kigumi/internal/cli/exit"
	"kigumi/internal/cli/ops"
	"kigumi/internal/cli/session"
)

type options = ops.GetOptions

func parseOptions(cmd *cobra.Command, args []string) (options, error) {
	opts := options{Session: session.Read(cmd), Target: "."}
	targetSet := false
	for _, a := range args {
		if st, err := os.Stat(a); err == nil && (st.IsDir() || strings.HasSuffix(a, ".kg")) {
			if targetSet {
				return opts, &exit.ValueError{Err: errors.NewErrf("get takes one module root or script target; got both %s and %s", opts.Target, a)}
			}
			opts.Target = a
			targetSet = true
		} else if strings.HasSuffix(a, ".kg") {
			return opts, &exit.ValueError{Err: errors.NewErrf("no such file: %s", a)}
		} else if opts.Add == "" {
			opts.Add = a
		} else {
			return opts, &exit.ValueError{Err: errors.NewErrf("%s is neither a module path nor an existing module root or script", a)}
		}
	}
	f := cmd.Flags()
	opts.Update, _ = f.GetBool("update")
	opts.Refresh, _ = f.GetBool("refresh-revisions")
	opts.Lock, _ = f.GetBool("lock")
	opts.URL, _ = f.GetString("url")
	opts.Alias, _ = f.GetString("alias")
	opts.DiffJSON, _ = f.GetBool("diff-json")
	opts.Offline, _ = f.GetBool("offline")
	return opts, nil
}
