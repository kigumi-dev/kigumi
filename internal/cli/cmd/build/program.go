package build

import (
	"bytes"
	"fmt"
	"os"
	"strings"

	"kigumi/internal/base/errors"
	"kigumi/internal/cli/exit"
	"kigumi/internal/cli/session"
	"kigumi/internal/toolchain/driver"
	"kigumi/internal/toolchain/policy"
)

func runProgram(io session.IO, opts options, file *driver.ParsedBuildFile) error {
	s := opts.session
	pol := s.Policy()
	target, err := s.Target()
	if err != nil {
		return &exit.ValueError{Err: err}
	}
	p, ok, err := driver.LoadBuildProgramParsed(opts.root, file, driver.LoadOptions{Workspace: s.Workspace, StdRoot: s.StdRoot(), NoLocal: s.NoLocal || session.LocalOff(), SizeMin: opts.shape.sizeMin, Offline: s.Offline, Policy: pol, ZigPath: session.ZigPath(), ZigHome: session.ZigHome(), PackageCache: session.PackageCache(), VerifyPasses: session.VerifyPasses(), Compiler: session.CompilerOptions()})
	if err != nil {
		exit.PrintError(io.Err, err, false)
		return exit.Code(1)
	}
	if !ok {
		return errors.NewErrf("%s has no %s", opts.root, driver.BuildFileName)
	}
	report := policy.Evaluate(p.Module.Violations, pol, s.ReleaseViolations(true)...)
	fmt.Fprint(io.Err, report.Render())
	if report.HasErrors() {
		return exit.Code(1)
	}
	// EvalBuild enforces BuildOutputLimit across both streams, so these buffers stay bounded.
	var progOut, progErr bytes.Buffer
	g, err := p.Run(target, opts.extra, opts.outDir, &progOut, &progErr)
	if progOut.Len() > 0 {
		_, _ = io.Err.Write(progOut.Bytes())
	}
	if progErr.Len() > 0 {
		_, _ = io.Err.Write(progErr.Bytes())
	}
	if err != nil {
		exit.PrintError(io.Err, errors.WrapErr(err, driver.BuildFileName), false)
		return exit.Code(1)
	}
	roots, err := p.DescriptorRoots()
	if err != nil {
		return err
	}
	descriptors, err := driver.LoadFrameworks(roots)
	if err != nil {
		return err
	}
	compiler := session.CompilerOptions()
	if cc, err := driver.CCompilerFor(p.Module); err != nil {
		exit.PrintError(io.Err, errors.WrapErr(err, "build"), false)
		return exit.Code(1)
	} else {
		compiler.CCompilerArgv = cc
	}
	rg, err := driver.ResolveGraph(compiler, g, descriptors)
	if err != nil {
		exit.PrintError(io.Err, errors.WrapErr(err, driver.BuildFileName), false)
		return exit.Code(1)
	}
	if opts.plan {
		plan, stats := driver.PlanJSONWithStats(rg, p)
		if len(stats.ToolchainErrors) > 0 {
			for _, msg := range stats.ToolchainErrors {
				exit.PrintError(io.Err, errors.NewErrf("build: %s", msg), false)
			}
			return exit.Code(1)
		}
		if len(stats.EntryErrors) > 0 {
			for _, msg := range stats.EntryErrors {
				exit.PrintError(io.Err, errors.NewErrf("build: %s", msg), false)
			}
			return exit.Code(1)
		}
		fmt.Fprint(io.Out, plan)
		return nil
	}
	secrets := map[string]string{}
	for _, spec := range opts.secrets {
		name, path, ok := strings.Cut(spec, "=")
		if !ok {
			return &exit.ValueError{Err: errors.NewErrf("--secret takes name=file, not %q", spec)}
		}
		secrets[name] = path
	}
	for _, s := range rg.Graph.Secrets {
		if _, ok := secrets[s.Name]; !ok {
			if file := session.SecretFile(s.Name); file != "" {
				secrets[s.Name] = file
			}
		}
	}
	reports := map[string]driver.BuildReport{}
	exec := driver.ExecOptions{CacheTools: opts.cacheTools, Secrets: secrets, CFlags: session.CFlags(), ToolEnv: session.ToolEnv(), ToolEnvSource: os.Environ(), Reproducible: opts.reproducible, Env: session.CCEnv(), Link: opts.shape.link, SizeMin: opts.shape.sizeMin, Reports: reports, Progress: opts.progress.stage}
	if err := driver.ExecuteGraph(p, rg, opts.outDir, exec, io.Err); err != nil {
		exit.PrintError(io.Err, errors.WrapErr(err, "build"), false)
		return exit.Code(1)
	}
	fmt.Fprint(io.Err, buildSummary(s, p.Module, pol, opts.reproducible, driver.ToolCapabilities(rg.Graph), reports).Render())
	return nil
}
