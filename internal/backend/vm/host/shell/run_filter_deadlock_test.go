package shell

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"kigumi/internal/compiler/syntax"
)

// earlyExitPlan is ARG3-3's reproduction: a producer far larger than a pipe
// buffer, an in-process filter, and a downstream command that exits after one
// byte. Without cancelling the filter's pipe the filter blocks forever.
func earlyExitPlan() *Plan {
	return &Plan{Stages: []Stage{
		{Argv: []string{"sh", "-c", "head -c 200000 /dev/zero"}},
		{Filter: CatFilter()},
		{Argv: []string{"head", "-c", "1"}},
	}}
}

// TestRunFilterDownstreamExitsEarly pins ARG3-3 for the capturing runner:
// the pipeline must finish, return its final byte and one status per stage.
func TestRunFilterDownstreamExitsEarly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX sh, head and /dev/zero")
	}
	type result struct {
		out      []byte
		statuses []int
		err      error
	}
	cwd := t.TempDir()
	done := make(chan result, 1)
	go func() {
		out, _, statuses, err := Run(earlyExitPlan(), cwd)
		done <- result{out, statuses, err}
	}()
	select {
	case r := <-done:
		if r.err != nil {
			t.Fatalf("pipeline: %v", r.err)
		}
		if len(r.statuses) != 3 {
			t.Fatalf("statuses = %v, want one per stage", r.statuses)
		}
		if !bytes.Equal(r.out, []byte{0}) {
			t.Fatalf("stdout = %q, want the one zero byte head copied", r.out)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("pipeline deadlocked: the in-process filter never unblocked after head exited")
	}
}

// TestRunHereFilterDownstreamExitsEarly is the same pipeline in the
// foreground runner, which has its own stage loop and must also cancel the
// filter's upstream pipe.
func TestRunHereFilterDownstreamExitsEarly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX sh, head and /dev/zero")
	}
	var out, errOut bytes.Buffer
	cwd := t.TempDir()
	done := make(chan error, 1)
	go func() {
		statuses, err := RunHere(earlyExitPlan(), cwd, nil, &out, &errOut)
		if err == nil && len(statuses) != 3 {
			err = fmt.Errorf("statuses = %v, want one per stage", statuses)
		}
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("pipeline: %v", err)
		}
		if !bytes.Equal(out.Bytes(), []byte{0}) {
			t.Fatalf("stdout = %q, want the one zero byte head copied", out.String())
		}
	case <-time.After(20 * time.Second):
		t.Fatal("foreground pipeline deadlocked after the downstream command exited")
	}
}

// TestRunExternalProducerFilterEarlyExit pins that an external stage followed
// by a streaming filter marks the pipe it hands over as owned: when head exits,
// the filter must close the producer's pipe so the producer unblocks.
func TestRunExternalProducerFilterEarlyExit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX sh and head")
	}
	plan := &Plan{Stages: []Stage{
		{Argv: []string{"sh", "-c", "exec yes x"}},
		{Filter: GrepFilter("x")},
		{Argv: []string{"head", "-c", "1"}},
	}}
	type result struct {
		out      []byte
		statuses []int
		err      error
	}
	done := make(chan result, 1)
	go func() {
		out, _, statuses, err := Run(plan, t.TempDir())
		done <- result{out, statuses, err}
	}()
	select {
	case r := <-done:
		if r.err != nil {
			t.Fatalf("pipeline: %v", r.err)
		}
		if len(r.statuses) != 3 {
			t.Fatalf("statuses = %v, want one per stage", r.statuses)
		}
		if !bytes.Equal(r.out, []byte("x")) {
			t.Fatalf("stdout = %q, want x", r.out)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("external producer stayed blocked after the filter exited early")
	}
}

// TestRunHereStartupFailureWithBlockedFilterStdin pins that aborting a plan
// whose earlier filter is blocked reading caller stdin returns the startup
// error instead of waiting forever for the never-launched filter.
func TestRunHereStartupFailureWithBlockedFilterStdin(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a POSIX pipe")
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	plan := &Plan{Stages: []Stage{
		{Filter: CatFilter()},
		{Argv: []string{"/nonexistent-kigumi-run-here"}},
	}}
	var out, errOut bytes.Buffer
	done := make(chan error, 1)
	go func() {
		_, err := RunHere(plan, t.TempDir(), r, &out, &errOut)
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("a missing program must fail")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("abort hung waiting for a filter blocked on caller stdin")
	}
}

// TestRunTeeDevFullReportsWriteError pins ARG3-8 for the VM: tee to a full
// device must fail the run instead of reporting success.
func TestRunTeeDevFullReportsWriteError(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("/dev/full is a Linux device")
	}
	if _, err := os.Stat("/dev/full"); err != nil {
		t.Skipf("/dev/full is unavailable: %v", err)
	}
	plan := &Plan{Stages: []Stage{
		{Argv: []string{"printf", "x"}},
		{Filter: TeeFilter("/dev/full", false, "")},
	}}
	if _, _, _, err := Run(plan, t.TempDir()); err == nil {
		t.Fatal("tee to /dev/full must report the write error")
	}
}

// TestApplyRedirectsRejectsFdAboveTwo pins the VM to the native runner:
// only descriptors 0, 1 and 2 may be redirected, and the message names the
// offending descriptor.
func TestApplyRedirectsRejectsFdAboveTwo(t *testing.T) {
	fds := fdTable{bytes.NewReader(nil), io.Discard, io.Discard}
	_, err := applyRedirects(&fds, []Redirect{{Op: syntax.RedirOut, Fd: 3, Target: "out"}}, t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "only file descriptors 0, 1 and 2 can be redirected, got 3") {
		t.Fatalf("fd 3 redirect error = %v", err)
	}
}

// TestApplyRedirectsRejectsSignedDupTarget pins `2>&+1` to rejection on both
// engines: a duplicate target is ASCII digits only, not strconv.Atoi.
func TestApplyRedirectsRejectsSignedDupTarget(t *testing.T) {
	fds := fdTable{bytes.NewReader(nil), io.Discard, io.Discard}
	_, err := applyRedirects(&fds, []Redirect{{Op: syntax.RedirDupOut, Fd: 2, Target: "+1"}}, t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "is not a file descriptor that can be duplicated") {
		t.Fatalf("`2>&+1` error = %v", err)
	}
}

// TestApplyRedirectsAcceptsPlainDup keeps the strict parser from rejecting
// the form it must keep accepting.
func TestApplyRedirectsAcceptsPlainDup(t *testing.T) {
	w := io.Discard
	fds := fdTable{bytes.NewReader(nil), w, io.Discard}
	_, err := applyRedirects(&fds, []Redirect{{Op: syntax.RedirDupOut, Fd: 2, Target: "1"}}, t.TempDir())
	if err != nil {
		t.Fatalf("`2>&1`: %v", err)
	}
	if fds[2] != any(w) {
		t.Fatalf("fd 2 = %v, want the writer fd 1 held", fds[2])
	}
}
