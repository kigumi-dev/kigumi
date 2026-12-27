package ops

import (
	stderrors "errors"
	"fmt"

	baseerrors "kigumi/internal/base/errors"
	"kigumi/internal/cli/exit"
	"kigumi/internal/cli/session"
	"kigumi/internal/lang/diag"
	"kigumi/internal/toolchain/driver"
	"kigumi/internal/toolchain/policy"
	"kigumi/internal/toolchain/workspace"
)

type CheckOptions struct {
	Session session.Session
	Target  string
	Diag    session.DiagOptions
}

func refuseStd(opts CheckOptions) error {
	if !opts.Session.InStd(opts.Target) {
		return nil
	}
	return &exit.ValueError{Err: stderrors.New("std is checked through the programs that import it; use `kigumi check <program>` or the std test suite")}
}

func RunCheck(io session.IO, opts CheckOptions) error {
	if err := refuseStd(opts); err != nil {
		return err
	}
	// The default path answers from the package-unit cache; a machine format or
	// acceptance filter needs structured diagnostics, so it checks the whole module.
	if opts.Diag.Filtering() {
		return runCheckReport(io, opts)
	}
	s := opts.Session
	m, err := s.LoadSettled(opts.Target, true, io.Err)
	if err != nil {
		return err
	}
	extra := append(s.ReleaseViolations(false), linkIdentityViolations(s, m)...)
	report := policy.Evaluate(m.Violations, s.Policy(), extra...)
	fmt.Fprint(io.Err, report.Render())
	if report.HasErrors() {
		return exit.Code(1)
	}
	res, err := driver.CheckUnits(m)
	if err != nil {
		return baseerrors.WrapErr(err, "check module")
	}
	fmt.Fprint(io.Err, res.Render())
	if checkBuildFile(io, opts, m.Root) || res.HasErrors() {
		return exit.Code(1)
	}
	return nil
}

func CheckWorkspace(io session.IO, opts CheckOptions, resolved *workspace.Resolved, members []workspace.Member) error {
	if len(members) > 0 {
		opts.Target = members[0].Directory
	}
	opts.Session.Workspace = resolved
	if opts.Diag.Filtering() {
		rep, err := session.NewReport(opts.Diag, io.Err)
		if err != nil {
			return err
		}
		for _, member := range members {
			opts.Target = member.Directory
			if err := addModuleReport(io, opts, rep); err != nil {
				message := fmt.Sprintf("%s: %v", member.Path, err)
				rep.Text(message + "\n")
				rep.AddMachine(nil, []diag.Diagnostic{{Severity: diag.Error, Msg: message}})
			}
		}
		return finish(io, rep)
	}
	failed := false
	for _, member := range members {
		opts.Target = member.Directory
		if err := RunCheck(io, opts); err != nil {
			failed = true
			var reported *exit.Error
			if !stderrors.As(err, &reported) {
				exit.PrintError(io.Err, baseerrors.WrapErrf(err, "%s", member.Path), false)
			}
		}
	}
	if failed {
		return exit.Code(1)
	}
	return nil
}

// runCheckReport checks the module with the shared diagnostic report: the machine
// schema, the allow list, the baseline and --deny-warnings all read the same
// structured diagnostics, and the exit code follows what survives them.
func runCheckReport(io session.IO, opts CheckOptions) error {
	rep, err := session.NewReport(opts.Diag, io.Err)
	if err != nil {
		return err
	}
	if err := addModuleReport(io, opts, rep); err != nil {
		return err
	}
	return finish(io, rep)
}

func addModuleReport(io session.IO, opts CheckOptions, rep *session.Report) error {
	if err := refuseStd(opts); err != nil {
		return err
	}
	s := opts.Session
	m, err := s.LoadReport(opts.Target, true)
	if err != nil {
		return err
	}
	if ds := m.ParseDiags(); len(ds) > 0 {
		var src diag.Sources
		if m.FileStore != nil {
			src = m.FileStore
		}
		rep.Add(src, ds)
	}
	if m.HasParseErrors() {
		return nil
	}
	for _, v := range m.LoadWarnings() {
		rep.Add(nil, []diag.Diagnostic{{Severity: diag.Warning, Code: v.ID, Msg: v.Subject}})
	}
	extra := append(s.ReleaseViolations(false), linkIdentityViolations(s, m)...)
	policyReport := policy.Evaluate(m.Violations, s.Policy(), extra...)
	rep.AddPolicy(policyReport)
	if policyReport.HasErrors() {
		// A policy error refuses the build before the checker runs, as the
		// default path does.
		return nil
	}
	res, err := driver.Check(m)
	if err != nil {
		return baseerrors.WrapErr(err, "check module")
	}
	rep.Add(res, res.DiagnosticsAll())
	addBuildFile(io, opts, m.Root, rep)
	return nil
}

// finish writes the baseline and the machine document, then decides the exit:
// a surviving error, or a warning under --deny-warnings, fails the command.
// --write-baseline records the current state and exits successfully.
func finish(io session.IO, rep *session.Report) error {
	if err := rep.WriteBaseline(); err != nil {
		return baseerrors.WrapErr(err, "write baseline")
	}
	if err := rep.Emit(io.Out); err != nil {
		return baseerrors.WrapErr(err, "write diagnostics")
	}
	if rep.WritingBaseline() {
		return nil
	}
	if rep.Failed() {
		return exit.Code(1)
	}
	return nil
}

// checkBuildFile reports root's build.kg diagnostics next to the module's,
// whether or not the module itself checks: a broken build program never keeps
// `kigumi check` from checking the sources it builds.
func checkBuildFile(io session.IO, opts CheckOptions, root string) bool {
	bf, ok, err := loadBuildFile(opts, root)
	if err != nil {
		exit.PrintError(io.Err, baseerrors.WrapErr(err, driver.BuildFileName), false)
		return true
	}
	if !ok {
		return false
	}
	fmt.Fprint(io.Err, bf.Render())
	return bf.HasErrors()
}

// addBuildFile is checkBuildFile for the shared report: the same diagnostics,
// in the human layout and the machine schema.
func addBuildFile(io session.IO, opts CheckOptions, root string, rep *session.Report) {
	bf, ok, err := loadBuildFile(opts, root)
	if err != nil {
		msg := fmt.Sprintf("%s: %v", driver.BuildFileName, err)
		rep.Text(msg + "\n")
		rep.AddMachine(nil, []diag.Diagnostic{{Severity: diag.Error, Msg: msg}})
		return
	}
	if !ok {
		return
	}
	rep.Add(buildFileSources(bf), bf.Diagnostics())
}

// buildFileSources resolves build.kg's diagnostics: the checked result when
// the program parsed, else the tree's own file.
func buildFileSources(bf *driver.BuildFile) diag.Sources {
	if bf.Res != nil {
		return bf.Res
	}
	if bf.Tree != nil {
		return bf.Tree.File
	}
	return nil
}

func loadBuildFile(opts CheckOptions, root string) (*driver.BuildFile, bool, error) {
	s := opts.Session
	target, err := s.Target()
	if err != nil {
		return nil, false, nil
	}
	return driver.CheckBuildFile(root, driver.LoadOptions{
		Workspace:     s.Workspace,
		DisplayPrefix: s.DisplayPrefix(root),
		StdRoot:       s.StdRoot(),
		Target:        target,
		Policy:        s.Policy(),
		NoLocal:       s.NoLocal || session.LocalOff(),
		Offline:       s.Offline,
		ZigPath:       session.ZigPath(),
		ZigHome:       session.ZigHome(),
		VerifyPasses:  session.VerifyPasses(),
		Compiler:      session.CompilerOptions(),
		PackageCache:  session.PackageCache(),
	})
}

// linkIdentityViolations resolves Links against the host unless the target is mobile, which has no host library to find.
func linkIdentityViolations(s session.Session, m *driver.Module) []policy.Violation {
	target := session.CompilerOptions().Host
	if t, err := s.Target(); err == nil && t.Mobile() {
		target = t
	}
	return driver.LinkIdentityViolations(m, target)
}
