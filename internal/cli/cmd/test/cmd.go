// Package test implements `kigumi test`: run the test blocks of a module on the VM, or with --native as native programs.
package test

import (
	"github.com/spf13/cobra"

	"kigumi/internal/cli/session"
)

func New() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "test <module-root>",
		Short: "Run the test blocks of a module",
		Long: "Run the test blocks of a module.\n\n" +
			"A test's stable id is <package>::<name>, or <module>/<package>::<name> when the package path does not\n" +
			"already name the module. Tests take no arguments: host.args() is empty.\n\n" +
			"print and eprint are available in test block bodies and in helpers of loaded _test.kg files; ordinary\n" +
			"library functions still have no ambient output.\n\n" +
			"A test that reaches C code or another native-only construct cannot run on the VM: it is reported as SKIP\n" +
			"(native-only; run with --native) and counted separately. A run whose only skips are native-only exits 0;\n" +
			"`--native` runs those tests.",
		Args: cobra.ExactArgs(1),
		RunE: session.RunE(parseOptions, run),
	}
	cmd.Flags().Bool("list", false, "print every selected test's stable id and file:line, and run nothing")
	cmd.Flags().String("filter", "", "keep only tests whose stable id (<package>::<name>) contains this substring")
	cmd.Flags().Duration("timeout", 0, "report a single test that runs longer than this as TIME (0: no bound); the test is stopped at its next host effect")
	cmd.Flags().Duration("suite-timeout", 0, "stop starting new tests once the whole run has taken this long (0: no bound)")
	cmd.Flags().Bool("native", false, "build each test as a native program and run it, instead of running the VM; a test whose native build fails is reported as BUILD and counted failed")
	cmd.Flags().Bool("json", false, "stream versioned JSON test events on stdout instead of ok/FAIL/TIME lines")
	return cmd
}
