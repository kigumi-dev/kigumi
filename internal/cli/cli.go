// Package cli assembles the kigumi command tree.
package cli

import (
	"os"
	"strings"

	"github.com/spf13/cobra"

	"kigumi/internal/base/errors"
	"kigumi/internal/cli/cmd/build"
	"kigumi/internal/cli/cmd/check"
	"kigumi/internal/cli/cmd/doc"
	"kigumi/internal/cli/cmd/doctor"
	"kigumi/internal/cli/cmd/emit"
	"kigumi/internal/cli/cmd/expand"
	"kigumi/internal/cli/cmd/explain"
	"kigumi/internal/cli/cmd/fmt"
	"kigumi/internal/cli/cmd/get"
	"kigumi/internal/cli/cmd/lint"
	"kigumi/internal/cli/cmd/lsp"
	"kigumi/internal/cli/cmd/mod"
	"kigumi/internal/cli/cmd/parse"
	"kigumi/internal/cli/cmd/repl"
	"kigumi/internal/cli/cmd/run"
	"kigumi/internal/cli/cmd/schema"
	"kigumi/internal/cli/cmd/test"
	"kigumi/internal/cli/cmd/toolchain"
	versioncmd "kigumi/internal/cli/cmd/version"
	"kigumi/internal/cli/cmd/workspace"
	"kigumi/internal/cli/exit"
	"kigumi/internal/cli/session"
	"kigumi/internal/lang/diag"
	"kigumi/internal/toolchain/version"
)

// New builds the root command; a bare `kigumi file.kg [args]` runs the file, which is what a shebang line passes.
func New() *cobra.Command {
	root := &cobra.Command{
		Use:           "kigumi",
		Short:         "The Kigumi compiler and tooling",
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			switch {
			case len(args) == 0:
				return cmd.Help()
			case strings.HasSuffix(args[0], ".kg"):
				return run.Script(cmd, args)
			}
			return &exit.UsageError{Err: errors.NewErrf("unknown command %q", args[0])}
		},
	}
	root.Flags().SetInterspersed(false)
	root.PersistentFlags().String("std", "", "directory holding the std stubs (default: $KIGUMI_STD, ./std, or next to the executable)")
	root.PersistentFlags().BoolP("debug", "d", false, "print stack traces with internal errors")
	root.PersistentFlags().Bool("no-local", false, "ignore mod.local.kg and resolve dependencies as users of the module would")
	root.PersistentFlags().String("workspace", "", "explicit workspace file (workspace commands only)")
	root.PersistentFlags().Bool("no-workspace", false, "disable workspace selection without disabling local module overrides")
	root.PersistentFlags().String("target", "", "target triple such as x86_64-linux-musl or x86_64-freestanding (default: the host)")
	root.PersistentFlags().String("sys", "", "runtime system layer, posix, none, or sdk for a console target (default: from the target)")
	root.PersistentFlags().String("allocator", "", "default allocator profile: general or none (none rejects allocation outside `allocator` blocks)")
	root.PersistentFlags().String("profile", "", "allocation-failure profile: fatal-permitted (default) or recoverable-only (rejects any path that terminates on a refused allocation instead of returning it as a value)")
	root.PersistentFlags().String("blocking-executor", "", "async/blocking execution-agent profile: hosted (default, warns on a direct-blocking operation reachable from an async body) or a strict profile that rejects it instead - isr, alloc-free-executor, single-thread-event-loop")
	root.PersistentFlags().String("stack-profile", "", "stack policy: hosted-growable (default, reports the resource summary only) or strict (rejects an entry whose call chain is unbounded or unknown)")
	root.PersistentFlags().Int("stack-budget-kib", 0, "with --stack-profile strict, the available stack capacity in KiB a bounded entry must additionally fit under (default: no numeric budget)")
	root.PersistentFlags().String("color", "auto", "color diagnostics: auto (a terminal without NO_COLOR), always, or never")
	root.PersistentFlags().String("pretty", "auto", "pretty terminal output: auto (a terminal), always, or never")
	root.PersistentFlags().Bool("offline", false, "never fetch toolchains or dependencies on demand; report a diagnostic instead")
	root.PersistentPreRunE = func(cmd *cobra.Command, _ []string) error {
		mode, _ := cmd.Flags().GetString("color")
		color, err := session.Color(mode, os.Stderr)
		if err != nil {
			return &exit.ValueError{Err: err}
		}
		diag.UseColor(color)
		pretty, _ := cmd.Flags().GetString("pretty")
		if err := diag.UsePrettyMode(pretty); err != nil {
			return &exit.ValueError{Err: err}
		}
		opts := session.CompilerOptions()
		diag.UsePathRoots(opts.Cwd, opts.Home)
		return session.ValidateWorkspaceFlags(cmd)
	}
	root.Version = version.Display()
	root.SetVersionTemplate("kigumi version {{.Version}}\n")
	root.AddCommand(workspace.New(), parse.New(), fmt.New(), check.New(), lint.New(), run.New(), repl.New(), test.New(), build.New(), doc.New(), schema.New(), expand.New(), emit.New("schema"), emit.New("header"), get.New(), mod.New(), lsp.New(), explain.New(), doctor.New(), toolchain.New(), versioncmd.New())
	return root
}

// Debug reports whether --debug was given on the root.
func Debug(root *cobra.Command) func() bool {
	return func() bool {
		v, _ := root.PersistentFlags().GetBool("debug")
		return v
	}
}
