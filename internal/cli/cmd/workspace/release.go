package workspace

import (
	"encoding/json"
	"fmt"
	"path/filepath"

	"kigumi/internal/cli/ops"
	"kigumi/internal/cli/session"
	"kigumi/internal/toolchain/module"
	"kigumi/internal/toolchain/module/vcs"
	"kigumi/internal/toolchain/policy"
	releaseplan "kigumi/internal/toolchain/workspace/release"
)

func runRelease(io session.IO, opts options) error {
	s := opts.session
	extra := s.ReleaseViolations(true)
	if findings := policy.Evaluate(nil, policy.Release(), extra...); findings.HasErrors() {
		return fmt.Errorf("%s", findings.Render())
	}
	target, err := s.Target()
	if err != nil {
		return err
	}
	compiler := session.CompilerOptions()
	std, err := compiler.Abs(s.StdRoot())
	if err != nil {
		return err
	}
	stdHash, err := module.TreeHash(std)
	if err != nil {
		return err
	}
	dir := opts.chdir
	file := s.WorkspaceFile
	if file == "" {
		file = "workspace.kg"
	}
	if !filepath.IsAbs(file) {
		file, err = compiler.Abs(filepath.Join(dir, file))
		if err != nil {
			return err
		}
	}
	runner := releaseRunner{target: target, std: std, stdHash: stdHash, env: session.CCEnv()}
	report, runErr := releaseplan.Run(releaseplan.Options{
		Context: opts.ctx, Repository: dir, WorkspaceFile: file, Candidate: opts.release.Candidate, Tags: opts.release.Tags, Output: opts.release.Output, Compiler: compiler, Log: io.Err,
		Git:      vcs.Git{Look: compiler.LookTool, Env: ops.GitEnv(), Stderr: io.Err},
		Validate: runner.validate,
	})
	if opts.release.JSON {
		enc := json.NewEncoder(io.Out)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			return err
		}
	} else {
		fmt.Fprintf(io.Out, "release candidate %s: %s\nevidence: %s\n", report.Candidate, report.Status, opts.release.Output)
		for _, check := range report.Checks {
			fmt.Fprintf(io.Out, "%s %s: %s\n", check.Graph, check.Name, check.Status)
		}
	}
	return runErr
}
