package vm

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"kigumi/internal/compiler/mir"
	midir "kigumi/internal/compiler/mir/ir"
	"kigumi/internal/compiler/sem"
)

type Case struct {
	Func *midir.Func
	ID   TestID
	// Decl names the test's function by declaration, so another check of the module finds it.
	Decl sem.DeclID
	Site mir.Site
}

type Chunk struct {
	Stream string
	Data   []byte
}

// OutcomeNativeOnly marks a test whose code the VM cannot run but `kigumi test --native` can; it is reported as skipped and does not fail the run.
const OutcomeNativeOnly = "native-only"

// NativeOnlyMessage is why a native-only test was skipped.
const NativeOnlyMessage = "native-only; run with --native"

// Result is what one test did; Outcome is "pass", "fail", "timeout", "build" (the test could not be built, counted as failed), "skip" (Message says why) or OutcomeNativeOnly.
type Result struct {
	Outcome string
	Message string
	Site    mir.Site
	Took    time.Duration
	Chunks  []Chunk
}

// CaseRunner runs one test; a returned error ends the whole run.
type CaseRunner func(Case) (Result, error)

func selectTests(prog *mir.Program, module, pkg, filter string) []Case {
	var out []Case
	for _, f := range testFuncs(prog) {
		tc := Case{Func: f, ID: testIDOf(prog, module, f), Decl: prog.R.DeclID(f.Ent), Site: prog.EntitySite(f)}
		if pkg != "" && tc.ID.Package != pkg {
			continue
		}
		if filter == "" || strings.Contains(tc.ID.String(), filter) {
			out = append(out, tc)
		}
	}
	return out
}

// ReportTests lists or runs the tests of prog with run and prints the results in `kigumi test`'s formats.
func ReportTests(prog *mir.Program, opts TestRunOptions, run CaseRunner, out, errOut io.Writer) (failed int, err error) {
	cases := selectTests(prog, opts.Module, opts.Package, opts.Filter)
	if len(cases) == 0 && opts.Filter != "" {
		return 0, &NoTestsMatch{Filter: opts.Filter}
	}
	w := newEventWriter(out, opts.JSON)
	if opts.List {
		var writeErr error
		for _, tc := range cases {
			if opts.JSON {
				w.emit(testCaseEvent{FormatVersion: TestEventFormatVersion, Type: "testList", ID: tc.ID.String(), File: tc.Site.File, Line: tc.Site.Line})
				continue
			}
			_, werr := fmt.Fprintf(out, "%s\t%s:%d\n", tc.ID, tc.Site.File, tc.Site.Line)
			noteOutputError(&writeErr, werr)
		}
		noteOutputError(&writeErr, w.err)
		return 0, writeErr
	}

	var writeErr error
	w.emit(suiteStartEvent{FormatVersion: TestEventFormatVersion, Type: "suiteStart", Total: len(cases)})
	suiteStart := time.Now()
	var deadline time.Time
	if opts.SuiteTimeout > 0 {
		deadline = suiteStart.Add(opts.SuiteTimeout)
	}
	var passed, skipped, nativeOnly int
	var failures []testFailure
	for _, tc := range cases {
		if !deadline.IsZero() && time.Now().After(deadline) {
			skipped++
			w.emit(testCaseEvent{FormatVersion: TestEventFormatVersion, Type: "testSkip", ID: tc.ID.String(), File: tc.Site.File, Line: tc.Site.Line, Message: "suite timeout exceeded"})
			if !opts.JSON {
				noteOutputError(&writeErr, writeSkipLine(out, tc.ID.Name, "suite timeout exceeded"))
			}
			continue
		}
		res, err := run(tc)
		if err != nil {
			noteOutputError(&writeErr, w.err)
			if writeErr != nil {
				return failed, errors.Join(err, writeErr)
			}
			return failed, err
		}
		if res.Outcome == OutcomeNativeOnly {
			nativeOnly++
			w.emit(testCaseEvent{FormatVersion: TestEventFormatVersion, Type: "testSkip", ID: tc.ID.String(), File: tc.Site.File, Line: tc.Site.Line, Message: NativeOnlyMessage})
			if !opts.JSON {
				noteOutputError(&writeErr, writeSkipLine(out, tc.ID.Name, NativeOnlyMessage))
			}
			continue
		}
		if res.Outcome == "skip" {
			skipped++
			w.emit(testCaseEvent{FormatVersion: TestEventFormatVersion, Type: "testSkip", ID: tc.ID.String(), File: tc.Site.File, Line: tc.Site.Line, Message: res.Message})
			if !opts.JSON {
				noteOutputError(&writeErr, writeSkipLine(out, tc.ID.Name, res.Message))
			}
			continue
		}
		// Replay what the test wrote in the order it wrote it, so a captured stdout+stderr keeps its interleaving.
		for _, c := range res.Chunks {
			noteOutputError(&writeErr, replayChunk(w, opts, tc, c, out, errOut))
		}
		site := res.Site
		if res.Outcome == "fail" || res.Outcome == "timeout" || res.Outcome == "build" {
			failed++
			failures = append(failures, testFailure{id: tc.ID.String(), file: cmp.Or(site.File, tc.Site.File), line: cmp.Or(site.Line, tc.Site.Line)})
		} else {
			passed++
		}
		if site == (mir.Site{}) {
			site = tc.Site
		}
		w.emit(testCaseEvent{FormatVersion: TestEventFormatVersion, Type: eventType(res.Outcome), ID: tc.ID.String(), File: site.File, Line: site.Line, DurationMS: res.Took.Milliseconds(), Message: res.Message})
		if !opts.JSON {
			noteOutputError(&writeErr, writePlainLine(out, res.Outcome, tc.ID.Name))
		}
	}
	if !opts.JSON {
		noteOutputError(&writeErr, writeSummary(out, passed, failed, skipped, nativeOnly, failures))
	}
	w.emit(suiteEndEvent{FormatVersion: TestEventFormatVersion, Type: "suiteEnd", Total: len(cases), Passed: passed, Failed: failed, Skipped: skipped, NativeOnly: nativeOnly, DurationMS: time.Since(suiteStart).Milliseconds()})
	noteOutputError(&writeErr, w.err)
	return failed + skipped, writeErr
}

func noteOutputError(dst *error, err error) {
	if err != nil && *dst == nil {
		*dst = fmt.Errorf("write test output: %w", err)
	}
}

func replayChunk(w *eventWriter, opts TestRunOptions, tc Case, c Chunk, out, errOut io.Writer) error {
	switch {
	case len(c.Data) == 0:
	case opts.JSON:
		w.emit(testOutputEvent{FormatVersion: TestEventFormatVersion, Type: "testOutput", ID: tc.ID.String(), Stream: c.Stream, Message: string(c.Data)})
	case c.Stream == "stderr":
		_, err := errOut.Write(c.Data)
		return err
	default:
		_, err := out.Write(c.Data)
		return err
	}
	return nil
}
