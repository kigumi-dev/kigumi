package workspace

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"kigumi/internal/cli/session"
	"kigumi/internal/toolchain/module"
	"kigumi/internal/toolchain/module/vcs"
	"kigumi/internal/toolchain/policy"
	releaseplan "kigumi/internal/toolchain/workspace/release"
)

func releaseCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "release", Short: "Validate an immutable publication candidate without publishing", Args: cobra.NoArgs, RunE: runRelease}
	cmd.Flags().Bool("plan", false, "validate the candidate and write evidence; never publish")
	cmd.Flags().String("candidate", "", "full commit object ID of the candidate")
	cmd.Flags().StringArray("tag", nil, "planned Member.path=version; repeat for each public module")
	cmd.Flags().String("output", "", "new evidence directory outside the candidate repository")
	cmd.Flags().Bool("json", false, "print the complete validation report as JSON")
	return cmd
}

func runRelease(cmd *cobra.Command, _ []string) error {
	f := cmd.Flags()
	plan, _ := f.GetBool("plan")
	if !plan {
		return fmt.Errorf("workspace release requires --plan; publication is not supported")
	}
	s := session.Read(cmd)
	extra := s.ReleaseViolations(true)
	if findings := policy.Evaluate(nil, policy.Release(), extra...); findings.HasErrors() {
		return fmt.Errorf("%s", findings.Render())
	}
	target, err := s.Target()
	if err != nil {
		return err
	}
	std, err := filepath.Abs(s.StdRoot())
	if err != nil {
		return err
	}
	stdHash, err := module.TreeHash(std)
	if err != nil {
		return err
	}
	candidate, _ := f.GetString("candidate")
	tags, _ := f.GetStringArray("tag")
	output, _ := f.GetString("output")
	dir, _ := f.GetString("chdir")
	file := s.WorkspaceFile
	if file == "" {
		file = "workspace.kg"
	}
	if !filepath.IsAbs(file) {
		file, err = filepath.Abs(filepath.Join(dir, file))
		if err != nil {
			return err
		}
	}
	compiler := session.CompilerOptions()
	user, set := os.LookupEnv("GIT_ALLOW_PROTOCOL")
	runner := releaseRunner{session: s, target: target, std: std, stdHash: stdHash, env: session.CCEnv()}
	report, runErr := releaseplan.Run(releaseplan.Options{
		Context: cmd.Context(), Repository: dir, WorkspaceFile: file, Candidate: candidate, Tags: tags, Output: output, Compiler: compiler, Log: cmd.ErrOrStderr(),
		Git:      vcs.Git{Look: compiler.LookTool, Env: append(os.Environ(), "GIT_ALLOW_PROTOCOL="+vcs.Protocols(user, set)), Stderr: cmd.ErrOrStderr()},
		Validate: runner.validate,
	})
	asJSON, _ := f.GetBool("json")
	if asJSON {
		enc := json.NewEncoder(cmd.OutOrStdout())
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			return err
		}
	} else {
		fmt.Fprintf(cmd.OutOrStdout(), "release candidate %s: %s\nevidence: %s\n", report.Candidate, report.Status, output)
		for _, check := range report.Checks {
			fmt.Fprintf(cmd.OutOrStdout(), "%s %s: %s\n", check.Graph, check.Name, check.Status)
		}
	}
	return runErr
}
