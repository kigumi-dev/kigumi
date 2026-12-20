// Package doc implements `kigumi doc`: render the declarations of a module
// or of std as Markdown.
package doc

import (
	"github.com/spf13/cobra"

	"kigumi/internal/cli/session"
)

func New() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "doc [-o <dir>] [--all] [--html] <module-root|std>",
		Short: "Render the documentation of a module (or of std) as Markdown, or as a static HTML site",
		Long: `Render checked declarations as Markdown or a static HTML site.

--check-snippets validates annotated doc-comment fences before writing output:
  kigumi compile                checks a complete entry program
  kigumi run                    runs it in the VM and compares a following text stdout fence
  kigumi compile-fail E400       requires exactly the named set of semantic error codes

Snippets import public APIs explicitly and use the module's dependencies and
selected target. Run snippets deny host effects and allow at most 1,000,000 VM
steps, 256 calls, 16 MiB of VM allocations and 64 KiB per output stream.
Annotated snippets use top-level fences indented by at most three spaces.
Unannotated fences are display-only. Parse and dependency errors never satisfy
compile-fail. --allow-incomplete cannot be combined with --check-snippets.`,
		Args: cobra.ExactArgs(1),
		RunE: session.RunE(parseOptions, run),
	}
	cmd.Flags().StringP("output", "o", "", "directory for one .md per package plus README.md (default: stdout)")
	cmd.Flags().Bool("all", false, "include declarations without pub")
	cmd.Flags().Bool("html", false, "write a static HTML site (index.html and one page per package; std is mounted at docs/std) instead of Markdown")
	cmd.Flags().Bool("allow-incomplete", false, "render declarations despite semantic errors (parse and load errors still fail)")
	cmd.Flags().Bool("check-snippets", false, "check compile/run/compile-fail doc fences; run examples in the bounded VM sandbox")
	cmd.MarkFlagsMutuallyExclusive("allow-incomplete", "check-snippets")
	cmd.AddCommand(examplesCmd())
	return cmd
}

// examplesCmd renders examples/catalog.json, the file the example runner itself reads, as a Markdown or HTML catalog page.
func examplesCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "examples [-o <dir>] [--html] [<examples-root>]",
		Short: "Render the examples/ catalog (what each example shows, its oracle, its backends) as Markdown or HTML",
		Args:  cobra.MaximumNArgs(1),
		RunE:  session.RunE(parseExamplesOptions, runExamples),
	}
	cmd.Flags().StringP("output", "o", "", "directory for the catalog page (default: stdout)")
	cmd.Flags().Bool("html", false, "write the catalog as an HTML page instead of Markdown")
	return cmd
}
