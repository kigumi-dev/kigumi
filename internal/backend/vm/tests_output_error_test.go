package vm_test

import (
	"bytes"
	"errors"
	"testing"

	"kigumi/internal/backend/vm"
)

type failingOutputWriter struct{ err error }

func (w failingOutputWriter) Write([]byte) (int, error) { return 0, w.err }

func TestReportTestsPropagatesOutputErrorsSeparatelyFromResults(t *testing.T) {
	t.Parallel()
	prog := buildRunnableProgram(t, `import test from std/test

test "writes" {
    print "hello"
}

test "fails" {
    fail test.failure("boom")
}
`)
	errFull := errors.New("no space left on device")
	for _, tc := range []struct {
		name   string
		opts   vm.TestRunOptions
		failed int
	}{
		{"plain", vm.TestRunOptions{}, 1},
		{"list", vm.TestRunOptions{List: true}, 0},
		{"list-json", vm.TestRunOptions{List: true, JSON: true}, 0},
		{"json", vm.TestRunOptions{JSON: true}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var errOut bytes.Buffer
			failed, err := vm.RunTestsReporting(prog, tc.opts, failingOutputWriter{errFull}, &errOut)
			if err == nil || !errors.Is(err, errFull) {
				t.Fatalf("err = %v, want wrapped %v", err, errFull)
			}
			if failed != tc.failed {
				t.Errorf("failed = %d, want %d", failed, tc.failed)
			}
		})
	}

	t.Run("stderr", func(t *testing.T) {
		var out bytes.Buffer
		failed, err := vm.RunTestsReporting(prog, vm.TestRunOptions{}, &out, failingOutputWriter{errFull})
		if err == nil || !errors.Is(err, errFull) {
			t.Fatalf("err = %v, want wrapped %v", err, errFull)
		}
		if failed != 1 {
			t.Errorf("failed = %d, want 1", failed)
		}
	})

	t.Run("build outcome", func(t *testing.T) {
		failed, err := vm.ReportTests(prog, vm.TestRunOptions{}, func(tc vm.Case) (vm.Result, error) {
			return vm.Result{Outcome: "build", Message: "build failed"}, nil
		}, failingOutputWriter{errFull}, &bytes.Buffer{})
		if err == nil || !errors.Is(err, errFull) {
			t.Fatalf("err = %v, want wrapped %v", err, errFull)
		}
		if failed != 2 {
			t.Errorf("failed = %d, want 2", failed)
		}
	})
}
