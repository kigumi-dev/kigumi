package driver

import (
	"errors"
	"fmt"
	"io"
	"time"

	"kigumi/internal/backend/vm"
	"kigumi/internal/lang/diag"
)

// TestEventFormatVersion re-exports vm.TestEventFormatVersion: version
// cannot import vm (layering), so cli/doctor reads it through driver instead.
const TestEventFormatVersion = vm.TestEventFormatVersion

// TestRunOptions is RunOptions plus `kigumi test`'s reporting surface:
// stable ids, --list, one filter, per-test/suite timeouts and a JSON event stream.
type TestRunOptions struct {
	RunOptions
	// Filter keeps only tests whose stable id (<module>/<package>::<name>)
	// contains this substring.
	Filter string
	// List prints every selected id with its file:line and runs nothing.
	List bool
	// PerTestTimeout bounds one test; 0 means no bound.
	PerTestTimeout time.Duration
	// SuiteTimeout bounds the whole run; reaching it skips the rest.
	SuiteTimeout time.Duration
	// JSON streams versioned testEvent JSON lines instead of ok/FAIL/TIME text.
	JSON bool
	// Native, when set, builds every test as its own native program with these options and runs it, instead of running the VM.
	Native              *BuildOptions
	NativeBuildEvidence func(NativeTestBuildEvidence) error
	DeferNoMatch        bool
}

var ErrNoTestsMatch = errors.New("no test matches the filter")

// RunTestsReportingWith is RunTestsWith with the list/filter/timeout/JSON surface.
func RunTestsReportingWith(m *Module, opts TestRunOptions, stdout, stderr io.Writer) (int, error) {
	if opts.Native != nil {
		if err := checkNativeTarget(m, opts.Native); err != nil {
			return 1, err
		}
	}
	a, err := Analyze(m)
	if err != nil {
		return 1, err
	}
	a.Snapshot()
	if a.Res.HasErrors() {
		io.WriteString(stderr, a.Res.Render())
		return 1, nil
	}
	vmOpts := vm.TestRunOptions{
		Options:        vm.Options{Stdin: opts.Stdin, Cwd: m.cwdFor(opts.Cwd), NoAccel: opts.NoAccel, DenySignals: true, DenyExit: true, SecretSan: opts.SecretSan, FaultInjectAt: opts.FaultInjectAt},
		Module:         m.Name,
		Package:        m.targetPackagePath(),
		Filter:         opts.Filter,
		List:           opts.List,
		PerTestTimeout: opts.PerTestTimeout,
		SuiteTimeout:   opts.SuiteTimeout,
		JSON:           opts.JSON,
		Unsupported:    func(why string) string { return vmRefusalError(why).Error() },
		NativeOnly:     nativeOnlyRefusal,
	}
	var failed int
	if opts.Native != nil {
		failed, err = runNativeTests(m, a.Prog, vmOpts, opts, stdout, stderr)
	} else {
		failed, err = vm.RunTestsReporting(a.Prog, vmOpts, stdout, stderr)
	}
	var noMatch *vm.NoTestsMatch
	if errors.As(err, &noMatch) {
		if opts.DeferNoMatch {
			return 1, fmt.Errorf("%w: %s", ErrNoTestsMatch, noMatch)
		}
		fmt.Fprintf(stderr, "%s: %v\n", diag.Prefix("error"), noMatch)
		return 1, nil
	}
	if err != nil && opts.Native != nil {
		return 1, err
	}
	if err != nil {
		return 1, fmt.Errorf("%w (use `kigumi build` to run natively)", err)
	}
	if failed > 0 {
		return 1, nil
	}
	return 0, nil
}
