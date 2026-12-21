package shell

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
)

// execvpDefaultPath is the search path execvp uses when the environment has
// no PATH at all: glibc's confstr(_CS_PATH). A PATH that is set but empty is
// not this case, and searches only the current directory, as execvp does.
const execvpDefaultPath = "/bin:/usr/bin"

// execCommand builds a stage's command with execvp's argv[0] rules. Go's
// exec.Command searches PATH only, so an unset PATH makes it fail with ENOENT
// where native's execvp still finds the program in the default path.
func execCommand(argv []string, pathSet bool) *exec.Cmd {
	if program, ok := defaultPathProgram(argv[0], pathSet); ok {
		return exec.Command(program, argv[1:]...)
	}
	return exec.Command(argv[0], argv[1:]...)
}

// defaultPathProgram resolves name in execvp's default path, only when the
// environment has no PATH; ok is false when PATH is set or the lookup finds
// no executable, leaving exec.Command to report ENOENT as native would.
func defaultPathProgram(name string, pathSet bool) (string, bool) {
	if strings.ContainsRune(name, '/') {
		return "", false
	}
	if pathSet {
		return "", false
	}
	for _, dir := range strings.Split(execvpDefaultPath, ":") {
		path := filepath.Join(dir, name)
		info, err := os.Stat(path)
		if err != nil || info.IsDir() || info.Mode().Perm()&0o111 == 0 {
			continue
		}
		return path, true
	}
	return "", false
}

// stageRun tracks one running pipeline stage so a startup failure can stop
// and reap every stage already started, in the same order they ran in.
type stageRun struct {
	cmd    *exec.Cmd
	stderr *bytes.Buffer
	done   chan error // filter stages only
	out    io.Closer  // this stage's output pipe reader
	// start launches a filter goroutine; filters start only after every external stage, so a
	// later startup failure never leaves a stage-0 filter blocked reading caller stdin on abort.
	start func()
}

// Run starts every stage concurrently, chained through pipes, and
// collects the final stdout, all stderr and the exit statuses, in stage
// order. A startup failure stops and reaps the stages already started
// instead of leaking them.
func Run(p *Plan, cwd string) (stdout, stderr []byte, statuses []int, err error) {
	return RunWithPath(p, cwd, true, nil)
}

// RunWithPath is Run with the PATH search rule chosen by pathSet and the
// child environment given as env; a nil env inherits the process environment.
func RunWithPath(p *Plan, cwd string, pathSet bool, env []string) (stdout, stderr []byte, statuses []int, err error) {
	for _, st := range p.Stages {
		for _, a := range st.Argv {
			if strings.IndexByte(a, 0) >= 0 {
				return nil, nil, nil, errors.New("argument contains a NUL byte")
			}
		}
	}
	var input io.Reader = bytes.NewReader(nil)
	var upstream *os.File
	ownedInput := false
	var runs []*stageRun
	for _, st := range p.Stages {
		if st.Filter != nil {
			upstream = nil
			owned := ownedInput
			pr, pw := io.Pipe()
			fin := input
			done := make(chan error, 1)
			f := st.Filter
			start := func() {
				go func() {
					err := f(fin, pw)
					pw.CloseWithError(err)
					// The filter has stopped reading its upstream; close it so a producer blocked on a
					// full pipe wakes up instead of deadlocking the whole pipeline.
					if owned {
						closeReader(fin)
					}
					done <- err
				}()
			}
			runs = append(runs, &stageRun{done: done, out: pr, start: start})
			input = pr
			ownedInput = true
			continue
		}
		if len(st.Argv) == 0 && len(st.Redirs) == 0 {
			continue
		}
		redirectOnly := len(st.Argv) == 0
		var cmd *exec.Cmd
		if !redirectOnly {
			cmd = execCommand(st.Argv, pathSet)
			cmd.Dir = cwd
			cmd.Env = env
		}
		var stderrBuf bytes.Buffer
		pr, pw, perr := os.Pipe()
		if perr != nil {
			return abortPlan(runs, perr)
		}
		fds := fdTable{input, pw, &stderrBuf}
		opened, rerr := applyRedirects(&fds, st.Redirs, cwd)
		if rerr != nil {
			pr.Close()
			pw.Close()
			closeAll(opened)
			return abortPlan(runs, rerr)
		}
		// A redirect can take stdin away from the pipeline. Nothing will read
		// this stage's input then, so close it now or the upstream stage
		// blocks forever on a pipe with no reader. A redirect-only stage
		// never reads input either, so it releases owned input the same way.
		if ownedInput && (redirectOnly || any(input) != fds[0]) {
			closeReader(input)
			ownedInput = false
			if upstream != nil {
				upstream.Close()
				upstream = nil
			}
		}
		if redirectOnly {
			// The stage only applies its redirects and exits 0, like native's
			// empty-argv child: nothing is written to its pipeline output.
			pw.Close()
			closeAll(opened)
			done := make(chan error)
			close(done)
			runs = append(runs, &stageRun{done: done, out: pr})
			input, upstream = pr, pr
			ownedInput = true
			continue
		}
		stdin, pump, perr := stageStdin(fds[0], ownedInput && any(input) == fds[0])
		if perr != nil {
			pr.Close()
			pw.Close()
			closeAll(opened)
			return abortPlan(runs, perr)
		}
		cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, asWriter(fds[1]), asWriter(fds[2])
		serr := cmd.Start()
		if pump != nil {
			pump.Close()
		}
		ownedInput = false
		pw.Close()
		closeAll(opened)
		// The child has its own descriptor now. Holding a second reader on the
		// upstream pipe would keep the writer alive after this stage exits, so
		// `producer | head` would never finish.
		if upstream != nil {
			upstream.Close()
			upstream = nil
		}
		if serr != nil {
			pr.Close()
			return abortPlan(runs, errors.New("exec: "+OSErrText(serr)))
		}
		runs = append(runs, &stageRun{cmd: cmd, stderr: &stderrBuf, out: pr})
		input, upstream = pr, pr
		ownedInput = true
	}
	for _, r := range runs {
		if r.start != nil {
			r.start()
			r.start = nil
		}
	}
	out, rerr := io.ReadAll(input)
	var errBuf bytes.Buffer
	for _, r := range runs {
		if r.cmd != nil {
			werr := r.cmd.Wait()
			errBuf.Write(r.stderr.Bytes())
			code := 0
			if ee, ok := werr.(*exec.ExitError); ok {
				code = exitCode(ee)
			} else if werr != nil && rerr == nil {
				rerr = werr
			}
			statuses = append(statuses, code)
			continue
		}
		if ferr := <-r.done; ferr != nil && !errors.Is(ferr, io.ErrClosedPipe) && rerr == nil {
			rerr = ferr
		}
		statuses = append(statuses, 0)
	}
	closeStageOutputs(runs)
	if rerr != nil {
		return nil, nil, nil, rerr
	}
	return out, errBuf.Bytes(), statuses, nil
}

// closeStageOutputs releases every pipe reader the runner still holds. Run and
// RunHere close an intermediate reader once the next external stage owns the
// descriptor, but a filter stage consumes its upstream reader in-process and
// the final reader stays open through the capture. Without this, each external
// stage in a captured pipeline leaves one descriptor behind and a long-lived
// program hits EMFILE.
func closeStageOutputs(runs []*stageRun) {
	for _, r := range runs {
		if r.out != nil {
			r.out.Close()
			r.out = nil
		}
	}
}

// stageStdin gives an external stage its stdin. A reader that is already a
// file is handed over directly, but a pipe from an in-process filter is not a
// descriptor: os/exec would copy from it in a goroutine that stops at EPIPE
// without closing the source, leaving the filter blocked on a full pipe after
// a downstream command like `head -c 1` exits. Pump it through a fresh OS pipe
// instead; closeSource says the runner owns the reader and must close it when
// the pump stops, which is what unblocks the filter. The returned file is the
// parent's copy of the child's stdin and must be closed once the child has
// started.
func stageStdin(v any, closeSource bool) (io.Reader, *os.File, error) {
	if f, ok := v.(*os.File); ok {
		return f, nil, nil
	}
	c, ok := v.(io.Closer)
	r := asReader(v)
	if !ok || r == nil {
		return r, nil, nil
	}
	pr, pw, err := os.Pipe()
	if err != nil {
		return nil, nil, err
	}
	go func() {
		_, _ = io.Copy(pw, r)
		pw.Close()
		if closeSource {
			c.Close()
		}
	}()
	return pr, pr, nil
}

// closeReader releases a pipeline reader if it has a descriptor, so an
// upstream stage sees its pipe close instead of blocking on it.
func closeReader(r io.Reader) {
	if c, ok := r.(io.Closer); ok {
		c.Close()
	}
}

func closeAll(fs []*os.File) {
	for _, f := range fs {
		f.Close()
	}
}

// RunHere runs the plan in the foreground: stage 0 reads the given stdin,
// the last stage writes the given stdout and every stage writes the given
// stderr, so an interactive command keeps the terminal while a caller with
// buffers still sees the output. Nothing is captured or re-written by the
// runner, and statuses come back in stage order. A startup failure stops
// and reaps the stages already started.
func RunHere(p *Plan, cwd string, stdin io.Reader, stdout, stderr io.Writer) (statuses []int, err error) {
	return RunHereWithPath(p, cwd, stdin, stdout, stderr, true, nil)
}

// RunHereWithPath is RunHere with the PATH search rule chosen by pathSet and
// the child environment given as env; a nil env inherits the process environment.
func RunHereWithPath(p *Plan, cwd string, stdin io.Reader, stdout, stderr io.Writer, pathSet bool, env []string) (statuses []int, err error) {
	for _, st := range p.Stages {
		for _, a := range st.Argv {
			if strings.IndexByte(a, 0) >= 0 {
				return nil, errors.New("argument contains a NUL byte")
			}
		}
	}
	if stdin == nil {
		stdin = os.Stdin
	}
	if stdout == nil {
		stdout = os.Stdout
	}
	if stderr == nil {
		stderr = os.Stderr
	}
	var streamMu sync.Mutex
	stdout, stderr = inheritWriter(stdout, &streamMu), inheritWriter(stderr, &streamMu)
	input := stdin
	var upstream *os.File
	ownedInput := false
	var runs []*stageRun
	last := len(p.Stages) - 1
	for i, st := range p.Stages {
		final := i == last
		if st.Filter != nil {
			upstream = nil
			owned := ownedInput
			fin := input
			f := st.Filter
			done := make(chan error, 1)
			if final {
				start := func() {
					go func() {
						ferr := f(fin, stdout)
						if owned {
							closeReader(fin)
						}
						done <- ferr
					}()
				}
				runs = append(runs, &stageRun{done: done, start: start})
				continue
			}
			pr, pw := io.Pipe()
			start := func() {
				go func() {
					ferr := f(fin, pw)
					pw.CloseWithError(ferr)
					if owned {
						closeReader(fin)
					}
					done <- ferr
				}()
			}
			runs = append(runs, &stageRun{done: done, out: pr, start: start})
			input = pr
			ownedInput = true
			continue
		}
		if len(st.Argv) == 0 && len(st.Redirs) == 0 {
			continue
		}
		redirectOnly := len(st.Argv) == 0
		var cmd *exec.Cmd
		if !redirectOnly {
			cmd = execCommand(st.Argv, pathSet)
			cmd.Dir = cwd
			cmd.Env = env
		}
		var pr, pw *os.File
		out := any(stdout)
		if !final {
			var perr error
			pr, pw, perr = os.Pipe()
			if perr != nil {
				return nil, abortRunHere(runs, perr)
			}
			out = pw
		}
		fds := fdTable{input, out, stderr}
		opened, rerr := applyRedirects(&fds, st.Redirs, cwd)
		if rerr != nil {
			if pw != nil {
				pw.Close()
			}
			if pr != nil {
				pr.Close()
			}
			closeAll(opened)
			return nil, abortRunHere(runs, rerr)
		}
		// As in Run: a redirect can take stdin away from the pipeline, so
		// release the input this stage will never read. A redirect-only
		// stage never reads input either.
		if ownedInput && (redirectOnly || any(input) != fds[0]) {
			closeReader(input)
			ownedInput = false
			if upstream != nil {
				upstream.Close()
				upstream = nil
			}
		}
		if redirectOnly {
			// The stage only applies its redirects and exits 0, like native's
			// empty-argv child: nothing is written to its pipeline output.
			if pw != nil {
				pw.Close()
			}
			closeAll(opened)
			done := make(chan error)
			close(done)
			runs = append(runs, &stageRun{done: done, out: pr})
			if !final {
				input, upstream = pr, pr
				ownedInput = true
			}
			continue
		}
		stdin, pump, perr := stageStdin(fds[0], ownedInput && any(input) == fds[0])
		if perr != nil {
			if pw != nil {
				pw.Close()
			}
			if pr != nil {
				pr.Close()
			}
			closeAll(opened)
			return nil, abortRunHere(runs, perr)
		}
		cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, asWriter(fds[1]), asWriter(fds[2])
		serr := cmd.Start()
		if pump != nil {
			pump.Close()
		}
		ownedInput = false
		if pw != nil {
			pw.Close()
		}
		closeAll(opened)
		// The child has its own descriptor now, as in Run.
		if upstream != nil {
			upstream.Close()
			upstream = nil
		}
		if serr != nil {
			if pr != nil {
				pr.Close()
			}
			return nil, abortRunHere(runs, errors.New("exec: "+OSErrText(serr)))
		}
		runs = append(runs, &stageRun{cmd: cmd, out: pr})
		if !final {
			input, upstream = pr, pr
			ownedInput = true
		}
	}
	for _, r := range runs {
		if r.start != nil {
			r.start()
			r.start = nil
		}
	}
	for _, r := range runs {
		if r.cmd != nil {
			werr := r.cmd.Wait()
			code := 0
			if ee, ok := werr.(*exec.ExitError); ok {
				code = exitCode(ee)
			} else if werr != nil && err == nil {
				err = werr
			}
			statuses = append(statuses, code)
			continue
		}
		if ferr := <-r.done; ferr != nil && !errors.Is(ferr, io.ErrClosedPipe) && err == nil {
			err = ferr
		}
		statuses = append(statuses, 0)
	}
	closeStageOutputs(runs)
	return statuses, err
}

// abortRunHere is abortPlan for a foreground run, which has no captured
// output to return: only the startup error matters.
func abortRunHere(runs []*stageRun, rerr error) error {
	_, _, _, err := abortPlan(runs, rerr)
	return err
}

// inheritWriter keeps an *os.File as-is so the child gets the descriptor
// itself, and serializes the writes of the copy goroutines os/exec starts
// for any other writer. Several stages' stderr and a filter's stdout can be
// copied at once, so without the lock a buffer would race.
func inheritWriter(w io.Writer, mu *sync.Mutex) io.Writer {
	if _, ok := w.(*os.File); ok {
		return w
	}
	return &lockedWriter{mu: mu, w: w}
}

type lockedWriter struct {
	mu *sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

// abortPlan stops and reaps every stage already started: it closes each
// stage's output pipe (unblocking a filter goroutine stuck writing to a
// downstream that will never start) and kills and waits any started
// external command.
func abortPlan(runs []*stageRun, rerr error) (stdout, stderr []byte, statuses []int, err error) {
	for _, r := range runs {
		if r.out != nil {
			r.out.Close()
		}
		if r.cmd != nil {
			r.cmd.Process.Kill()
			r.cmd.Wait()
		}
		if r.done != nil && r.start == nil {
			<-r.done
		}
	}
	return nil, nil, nil, rerr
}

// exitCode is the exit status, or 128 plus the signal number for a child a signal killed, as sh reports it.
func exitCode(ee *exec.ExitError) int {
	if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return 128 + int(ws.Signal())
	}
	return ee.ExitCode()
}
