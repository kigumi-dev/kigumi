package get

import (
	"os"
	"strings"

	"github.com/spf13/cobra"

	"kigumi/internal/base/errors"
	"kigumi/internal/cli/exit"
	"kigumi/internal/cli/session"
)

type options struct {
	session  session.Session
	target   string
	add      string
	url      string
	alias    string
	update   bool
	refresh  bool
	lock     bool
	diffJSON bool
	offline  bool
}

func parseOptions(cmd *cobra.Command, args []string) (options, error) {
	opts := options{session: session.Read(cmd), target: "."}
	for _, a := range args {
		if st, err := os.Stat(a); err == nil && (st.IsDir() || strings.HasSuffix(a, ".kg")) {
			opts.target = a
		} else if strings.HasSuffix(a, ".kg") {
			return opts, &exit.ValueError{Err: errors.NewErrf("no such file: %s", a)}
		} else if opts.add == "" {
			opts.add = a
		} else {
			return opts, &exit.ValueError{Err: errors.NewErrf("%s is neither a module path nor an existing module root or script", a)}
		}
	}
	f := cmd.Flags()
	opts.update, _ = f.GetBool("update")
	opts.refresh, _ = f.GetBool("refresh-revisions")
	opts.lock, _ = f.GetBool("lock")
	opts.url, _ = f.GetString("url")
	opts.alias, _ = f.GetString("alias")
	opts.diffJSON, _ = f.GetBool("diff-json")
	opts.offline, _ = f.GetBool("offline")
	return opts, nil
}
