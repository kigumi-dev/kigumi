package driver

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"kigumi/internal/backend/vm"
	"kigumi/internal/compiler/mir"
)

// The runtime writes this line to stderr when a test program returns normally, so an exit(0) from inside the test is not a pass.
const testDoneLine = "\x1ekigumi-test-done\x1e\n"

// runNativeTests reports prog's tests like the VM run does, building and running each test as its own native program.
func runNativeTests(m *Module, prog *mir.Program, vmOpts vm.TestRunOptions, opts TestRunOptions, stdout, stderr io.Writer) (int, error) {
	dir, err := os.MkdirTemp("", "kigumi-native-test")
	if err != nil {
		return 1, err
	}
	defer os.RemoveAll(dir)
	n := 0
	return vm.ReportTests(prog, vmOpts, func(tc vm.Case) (vm.Result, error) {
		n++
		return runNativeTest(m, tc, filepath.Join(dir, fmt.Sprintf("t%d", n)), opts)
	}, stdout, stderr)
}

// checkNativeTarget refuses a target the tests cannot run on, before any test is built.
func checkNativeTarget(m *Module, b *BuildOptions) error {
	host := m.compiler.HostOrAmbient()
	t := b.Target
	if t.OS == "" {
		return nil
	}
	if t.Archive() || t.OS != host.OS || t.Arch != host.Arch {
		return fmt.Errorf("--native runs the tests on this machine (%s/%s), not on the target %s/%s", host.OS, host.Arch, t.OS, t.Arch)
	}
	return nil
}

type orderedOutput struct {
	mu     sync.Mutex
	chunks []vm.Chunk
}

func (o *orderedOutput) stream(name string) io.Writer {
	return writerFunc(func(p []byte) (int, error) {
		o.mu.Lock()
		defer o.mu.Unlock()
		o.chunks = append(o.chunks, vm.Chunk{Stream: name, Data: bytes.Clone(p)})
		return len(p), nil
	})
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

func runNativeTest(m *Module, tc vm.Case, exe string, opts TestRunOptions) (vm.Result, error) {
	build := *opts.Native
	build.Root = tc.Func.Ent
	build.CFlags = append(append([]string{}, build.CFlags...), "-DKIGUMI_TEST_HARNESS")
	if opts.NativeBuildEvidence != nil && build.Report == nil {
		build.Report = &BuildReport{}
	}
	var diags bytes.Buffer
	ok, err := BuildWith(m, exe, &diags, build)
	if err != nil {
		return vm.Result{}, err
	}
	if !ok {
		return vm.Result{Outcome: "build", Message: "build failed: " + firstLine(diags.String())}, nil
	}
	if opts.NativeBuildEvidence != nil {
		if err := recordNativeTestBuild(tc, exe, *build.Report, opts.NativeBuildEvidence); err != nil {
			return vm.Result{}, err
		}
	}
	ctx := context.Background()
	if opts.PerTestTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, opts.PerTestTimeout)
		defer cancel()
	}
	var rec orderedOutput
	cmd := exec.CommandContext(ctx, exe)
	stdin := opts.Stdin
	if stdin == nil {
		stdin = os.Stdin
	}
	cmd.Dir, cmd.Stdin, cmd.Stdout, cmd.Stderr = m.cwdFor(opts.Cwd), stdin, rec.stream("stdout"), rec.stream("stderr")
	start := time.Now()
	runErr := cmd.Run()
	res := vm.Result{Took: time.Since(start), Chunks: rec.chunks}
	done := dropDoneLine(&res)
	var exit *exec.ExitError
	switch {
	case runErr == nil && done:
		res.Outcome = "pass"
	case runErr == nil:
		res.Outcome, res.Message = "fail", "test exited early with status 0"
		res.Chunks = append(res.Chunks, vm.Chunk{Stream: "stderr", Data: []byte(tc.ID.Name + ": " + res.Message + "\n")})
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		res.Outcome, res.Message = "timeout", fmt.Sprintf("test exceeded %s", opts.PerTestTimeout)
	case errors.As(runErr, &exit):
		res.Outcome, res.Message = "fail", failureText(&res, tc.ID.Name, exit)
	default:
		return vm.Result{}, runErr
	}
	return res, nil
}

// dropDoneLine removes the runtime's completion line from the chunks and reports whether it was there.
func dropDoneLine(res *vm.Result) bool {
	marker := []byte(testDoneLine)
	var stderr []byte
	for _, c := range res.Chunks {
		if c.Stream == "stderr" {
			stderr = append(stderr, c.Data...)
		}
	}
	at := bytes.Index(stderr, marker)
	if at < 0 {
		return false
	}
	end := at + len(marker)
	kept := make([]vm.Chunk, 0, len(res.Chunks)+1)
	pos := 0
	for _, c := range res.Chunks {
		if c.Stream != "stderr" {
			kept = append(kept, c)
			continue
		}
		cs, ce := pos, pos+len(c.Data)
		pos = ce
		if ce <= at || cs >= end {
			kept = append(kept, c)
			continue
		}
		lo, hi := max(at-cs, 0), min(end-cs, len(c.Data))
		if lo > 0 {
			kept = append(kept, vm.Chunk{Stream: "stderr", Data: c.Data[:lo]})
		}
		if hi < len(c.Data) {
			kept = append(kept, vm.Chunk{Stream: "stderr", Data: c.Data[hi:]})
		}
	}
	res.Chunks = kept
	return true
}

// failureText rewrites the runtime's final `error: <msg>` line into the VM's `<test>: <msg>` form and returns the message.
func failureText(res *vm.Result, name string, exit *exec.ExitError) string {
	for i := len(res.Chunks) - 1; i >= 0; i-- {
		c := &res.Chunks[i]
		if c.Stream != "stderr" {
			continue
		}
		text := string(c.Data)
		at := strings.LastIndex(text, "error: ")
		if at < 0 || (at > 0 && text[at-1] != '\n') {
			break
		}
		msg := strings.TrimSpace(text[at+len("error: "):])
		c.Data = []byte(text[:at] + name + ": " + msg + "\n")
		return msg
	}
	if i := strings.Index(chunkText(res, "stderr"), "panic: "); i >= 0 {
		return firstLine(chunkText(res, "stderr")[i:])
	}
	return "test " + exit.String()
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return line
}

func chunkText(res *vm.Result, stream string) string {
	var b strings.Builder
	for _, c := range res.Chunks {
		if c.Stream == stream {
			b.Write(c.Data)
		}
	}
	return b.String()
}
