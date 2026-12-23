package vm

import (
	"errors"
	"fmt"
	"io"

	"kigumi/internal/compiler/mir"
	midir "kigumi/internal/compiler/mir/ir"
	"kigumi/internal/lang/diag"
)

// RunTests runs every test block in entity order and reports each as
// `ok` or `FAIL` on out, with the error or panic on errOut; it returns the
// number of failed tests.
func RunTests(prog *mir.Program, opts Options, out, errOut io.Writer) (failed int, err error) {
	m := newMachine(prog, opts, out, errOut)
	var writeErr error
	for _, f := range testFuncs(prog) {
		name := m.r.Entity(f.Ent).Name
		ok := false
		m.resetStatics()
		cerr := m.catch(func() { ok = m.runTest(f, name) })
		if p, isPanic := cerr.(*Panic); isPanic {
			_, werr := fmt.Fprintf(errOut, "%s: %s\n", diag.Prefix("panic"), p.Msg)
			noteOutputError(&writeErr, werr)
		} else if cerr != nil {
			if writeErr != nil {
				return failed, errors.Join(cerr, writeErr)
			}
			return failed, cerr
		}
		if ok {
			if diag.PrettyFor(out) {
				_, werr := fmt.Fprintln(out, diag.Green(diag.IconSuccess+" ok   "+name))
				noteOutputError(&writeErr, werr)
			} else {
				_, werr := fmt.Fprintf(out, "ok   %s\n", name)
				noteOutputError(&writeErr, werr)
			}
		} else {
			failed++
			if diag.PrettyFor(out) {
				_, werr := fmt.Fprintln(out, diag.Red(diag.IconError+" FAIL "+name))
				noteOutputError(&writeErr, werr)
			} else {
				_, werr := fmt.Fprintf(out, "FAIL %s\n", name)
				noteOutputError(&writeErr, werr)
			}
		}
	}
	if f := m.writeFailureOf(); f != nil {
		noteOutputError(&writeErr, fmt.Errorf("%s: %w", f.stream, f.err))
	}
	return failed, writeErr
}

func (m *Machine) runTest(f *midir.Func, name string) bool {
	res := m.deref(m.call(f, nil))
	if res != nil && res.k == kVariant && res.ent == m.variantOf(m.r.Types.ResultEnt(), "Err") {
		if _, err := m.writeErr([]byte(fmt.Sprintf("%s: %s\n", name, m.display(m.errorMessage(res.fields[0]))))); err != nil {
			m.noteWriteError("stderr", err)
		}
		m.release(res)
		return false
	}
	m.release(res)
	return true
}
