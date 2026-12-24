package vm

import (
	"fmt"
	"io"
	"time"

	"kigumi/internal/compiler/mir"
	"kigumi/internal/lang/diag"
)

// TestRunOptions configures `kigumi test`'s surface over RunTests: stable ids, --list, one filter, per-test/suite deadlines and a JSON event stream.
type TestRunOptions struct {
	Options
	// Module prefixes every test's stable id; "" omits that segment.
	Module string
	// Package keeps only tests declared in this package path; "" keeps every package.
	Package string
	// Filter keeps only tests whose stable id contains this substring.
	Filter string
	// List prints ids (and file:line) instead of running anything.
	List bool
	// PerTestTimeout bounds one test; 0 means no bound.
	PerTestTimeout time.Duration
	// SuiteTimeout bounds the whole run; reaching it skips the rest.
	SuiteTimeout time.Duration
	// JSON streams testEvent JSON lines on out instead of ok/FAIL/TIME text.
	JSON bool
	// Unsupported renders the failure text for a test the VM cannot run; nil prints the bare gap.
	Unsupported func(why string) string
	// NativeOnly reports a refusal only the native build can answer; such a test is skipped, not failed.
	NativeOnly func(why string) bool
}

// RunTestsReporting is RunTests under the `kigumi test` surface (--list, filter, timeouts, JSON events); it returns the number of failed, timed-out and suite-timeout-skipped tests, since a run that could not finish is not green.
func RunTestsReporting(prog *mir.Program, opts TestRunOptions, out, errOut io.Writer) (failed int, err error) {
	m := newMachine(prog, opts.Options, out, errOut)
	support := newSupportIndex(prog, true)
	return ReportTests(prog, opts, func(tc Case) (Result, error) {
		if ok, why := support.check(tc.Func); !ok {
			if opts.NativeOnly != nil && opts.NativeOnly(why) {
				return Result{Outcome: OutcomeNativeOnly, Message: NativeOnlyMessage}, nil
			}
			res := Result{Outcome: "fail", Message: unsupportedText(opts, why)}
			if !opts.JSON {
				res.Chunks = []Chunk{{Stream: "stderr", Data: []byte(tc.ID.Name + ": " + res.Message + "\n")}}
			}
			return res, nil
		}
		m.resetStatics()
		res := runOneTest(m, tc.Func, tc.ID.Name, opts.PerTestTimeout, opts.JSON)
		if res.hardErr != nil {
			return Result{}, res.hardErr
		}
		if res.fresh != nil {
			m = res.fresh
		}
		if res.unsupported != "" && opts.NativeOnly != nil && opts.NativeOnly(res.unsupported) {
			return Result{Outcome: OutcomeNativeOnly, Message: NativeOnlyMessage}, nil
		}
		chunks := make([]Chunk, len(res.chunks))
		for i, c := range res.chunks {
			chunks[i] = Chunk{Stream: c.stream, Data: c.data}
		}
		return Result{Outcome: res.outcome, Message: res.message, Site: res.site, Took: res.took, Chunks: chunks}, nil
	}, out, errOut)
}

func unsupportedText(opts TestRunOptions, why string) string {
	if opts.Unsupported != nil {
		return opts.Unsupported(why)
	}
	return why + " is not supported by the VM"
}

func eventType(outcome string) string {
	switch outcome {
	case "pass":
		return "testPass"
	case "fail":
		return "testFail"
	case "timeout":
		return "testTimeout"
	case "build":
		return "testFail"
	default:
		return "test" + outcome
	}
}

func writePlainLine(out io.Writer, outcome, name string) error {
	if diag.PrettyFor(out) {
		var line string
		switch outcome {
		case "pass":
			line = diag.Green(diag.IconSuccess + " ok   " + name)
		case "fail":
			line = diag.Red(diag.IconError + " FAIL " + name)
		case "timeout":
			line = diag.Yellow(diag.IconTime + " TIME " + name)
		case "build":
			line = diag.Yellow(diag.IconBuild + " BUILD " + name)
		default:
			return nil
		}
		_, err := fmt.Fprintln(out, line)
		return err
	}
	switch outcome {
	case "pass":
		_, err := fmt.Fprintf(out, "ok   %s\n", name)
		return err
	case "fail":
		_, err := fmt.Fprintf(out, "FAIL %s\n", name)
		return err
	case "timeout":
		_, err := fmt.Fprintf(out, "TIME %s\n", name)
		return err
	case "build":
		_, err := fmt.Fprintf(out, "BUILD %s\n", name)
		return err
	}
	return nil
}

func writeSkipLine(out io.Writer, name, reason string) error {
	if diag.PrettyFor(out) {
		_, err := fmt.Fprintln(out, diag.Yellow(fmt.Sprintf("%s SKIP %s (%s)", diag.IconSkip, name, reason)))
		return err
	}
	_, err := fmt.Fprintf(out, "SKIP %s (%s)\n", name, reason)
	return err
}
