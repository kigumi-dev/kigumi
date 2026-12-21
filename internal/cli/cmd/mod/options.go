package mod

import (
	"context"

	"github.com/spf13/cobra"

	"kigumi/internal/cli/session"
)

type options struct {
	root string
	args []string
	url  string
	// alias is the import prefix for `mod add` or an alias-specific `mod replace`.
	alias string
	// update accepts the version changes tidy lists.
	update  bool
	session session.Session
}

func parseOptions(cmd *cobra.Command, args []string) (options, error) {
	opts := options{args: args, session: session.Read(cmd)}
	opts.root, _ = cmd.Flags().GetString("chdir")
	opts.update, _ = cmd.Flags().GetBool("update")
	opts.url, _ = cmd.Flags().GetString("url")
	opts.alias, _ = cmd.Flags().GetString("alias")
	return opts, nil
}

type pkgConfigOptions struct {
	ctx                   context.Context
	root, output, program string
	static, replace       bool
	names                 []string
}

func parsePkgConfigOptions(cmd *cobra.Command, args []string) (pkgConfigOptions, error) {
	f := cmd.Flags()
	root, _ := f.GetString("chdir")
	output, _ := f.GetString("output")
	program, _ := f.GetString("program")
	static, _ := f.GetBool("static")
	replace, _ := f.GetBool("replace")
	return pkgConfigOptions{ctx: cmd.Context(), root: root, output: output, program: program, static: static, replace: replace, names: args}, nil
}
