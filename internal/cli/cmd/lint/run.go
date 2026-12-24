package lint

import (
	"kigumi/internal/base/errors"
	"kigumi/internal/cli/exit"
	"kigumi/internal/cli/session"
	"kigumi/internal/compiler/sem"
	"kigumi/internal/lang/diag"
	"kigumi/internal/toolchain/driver"
)

func run(io session.IO, opts options) error {
	rep, err := session.NewReport(opts.diag, io.Err)
	if err != nil {
		return err
	}
	m, res, err := load(opts)
	if err != nil {
		return err
	}
	if opts.fix {
		if m.HasParseErrors() {
			rep.Text("kigumi: not applying fixes while the module has parse errors\n")
		} else if res != nil {
			ds := append(res.DiagnosticsAll(), m.ParseDiags()...)
			// A fix is only trustworthy once the module checks: rewriting a
			// file whose errors may themselves be fixed can leave the module
			// in a worse state, and an error's own fix (E700) does not remove
			// the error on its own.
			if hasErrorDiagnostic(ds) {
				rep.Text("kigumi: not applying fixes while the module has errors\n")
			} else {
				changed, err := applySafeFixes(m, ds)
				if err != nil {
					return err
				}
				if changed {
					m, res, err = load(opts)
					if err != nil {
						return err
					}
				}
			}
		}
	}
	if ds := m.ParseDiags(); len(ds) > 0 {
		rep.Add(sources(m, res), ds)
	}
	if m.HasParseErrors() {
		return finish(io, rep)
	}
	rep.Add(sources(m, res), res.DiagnosticsAll())
	return finish(io, rep)
}

// load parses the target and checks it unless parsing already failed; lint
// reports the parse diagnostics in that case and stops like check does.
func load(opts options) (*driver.Module, *sem.Result, error) {
	m, err := opts.session.LoadReport(opts.target, false)
	if err != nil {
		return nil, nil, err
	}
	if m.HasParseErrors() {
		return m, nil, nil
	}
	m.Lint = true
	res, err := driver.Check(m)
	if err != nil {
		return nil, nil, errors.WrapErr(err, "check module")
	}
	return m, res, nil
}

// hasErrorDiagnostic reports whether any diagnostic would fail the run, so the
// fix writer can leave the source alone.
func hasErrorDiagnostic(ds []diag.Diagnostic) bool {
	for _, d := range ds {
		if d.Severity == diag.Error {
			return true
		}
	}
	return false
}

func sources(m *driver.Module, res *sem.Result) diag.Sources {
	if m.FileStore != nil {
		return m.FileStore
	}
	if res != nil {
		return res
	}
	return nil
}

// finish writes the baseline and the machine document, then fails on a
// surviving error, or on a warning under --deny-warnings. Warnings alone are
// the ordinary lint result and exit 0.
func finish(io session.IO, rep *session.Report) error {
	if err := rep.WriteBaseline(); err != nil {
		return errors.WrapErr(err, "write baseline")
	}
	if err := rep.Emit(io.Out); err != nil {
		return errors.WrapErr(err, "write diagnostics")
	}
	if rep.WritingBaseline() {
		return nil
	}
	if rep.Failed() {
		return exit.Code(1)
	}
	return nil
}
