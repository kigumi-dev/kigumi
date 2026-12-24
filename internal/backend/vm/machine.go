package vm

import (
	"cmp"
	stderrors "errors"
	"fmt"
	"io"

	"kigumi/internal/compiler/mir"
	midir "kigumi/internal/compiler/mir/ir"
	opdef "kigumi/internal/compiler/mir/ops"
	"kigumi/internal/compiler/sem"
	"kigumi/internal/lang/diag"
)

// Panic is a program abort; Site is the panicking instruction's user frame, zero when none (e.g. out of memory).
type Panic struct {
	Msg  string
	Site mir.Site
	// Sandbox marks a budget abort, never contained as a worker's own fault.
	Sandbox bool
	// Limit names the exceeded budget ("step limit of N steps"); empty for any other panic.
	Limit string
}

func (p *Panic) Error() string { return "panic: " + p.Msg }

// Unsupported reports an instruction or primitive the VM does not run yet.
type Unsupported struct {
	What string
	// Site is the call that reached a native-only function; zero when the gap has no single call.
	Site mir.Site
}

// Text is the failure message shared by runs and tests, with the call site when known.
func (u *Unsupported) Text() string {
	if u.Site.File == "" {
		return u.What + " is not supported by the VM"
	}
	return fmt.Sprintf("%s is not supported by the VM (called from %s:%d)", u.What, u.Site.File, u.Site.Line)
}

func (u *Unsupported) Error() string { return "vm: " + u.What + " is not supported" }

// Options is what the host hands a run: the program arguments, stdin,
// the directory relative paths resolve against, and whether the Kigumi
// bodies of host-backed std functions run instead of the accelerators.
type Options struct {
	Args    []string
	Stdin   io.Reader
	Cwd     string
	NoAccel bool
	// Sandbox refuses host effects and bounds the run by StepLimit
	// instructions, DepthLimit nested calls and MemoryLimit allocated
	// bytes, so a comptime block or build program fails
	// with a diagnostic instead of hanging or exhausting RAM. MemoryLimit
	// of 0 leaves allocation unbounded (EvalBuild does not set it).
	Sandbox bool
	// SandboxWhat names the sandboxed code in a limit message; "" reads "comptime block".
	SandboxWhat string
	StepLimit   int
	DepthLimit  int
	MemoryLimit int64
	// DenySignals refuses Signals.watch instead of installing a real OS
	// handler: `kigumi test` runs in the same process as the CLI, and a
	// real sigaction/os-signal.Notify there would hijack the runner's own
	// Ctrl-C handling for the rest of the invocation.
	DenySignals bool
	// DenyExit makes `host.exit` a panic instead of ending the process, for
	// the same reason as DenySignals.
	DenyExit bool
	// FaultInjectAt mirrors rt_core.c's KIGUMI_FAIL_ALLOC_AT: the Nth
	// allocation attempt refuses instead of succeeding; 0 disables it.
	FaultInjectAt int64
	// FaultArmOnEprint mirrors KIGUMI_FAIL_ALLOC_ARM: no tick counts until the first eprint returns.
	FaultArmOnEprint bool
	// SecretSan turns on the VM's shadow checker: a value produced by
	// std/secret's classify is shadowed and reaching a sink aborts the run
	// with a "SecretSan:" diagnostic. It is off by default and changes no
	// semantics when false.
	SecretSan bool
	// Trace records the two-run trace (blocks, object-relative indices,
	// allocation events and RC operations) CompareTraces compares. It is
	// off by default.
	Trace bool
}

// Machine is one lane of a run: the interpreter state below belongs to the
// goroutine holding it, and sh is what every lane shares.
type Machine struct {
	p        *mir.Program
	r        *sem.Result
	out, err io.Writer
	opts     Options
	host     map[string]hostFn
	hostByOp map[opdef.ProviderOpId]hostFn
	sh       *shared
	// site is the call being dispatched, for primitives whose meaning
	// depends on the argument types at the call (ffi.sizeOf).
	site *midir.Inst
	// callRet is the result type of the call being dispatched, for a
	// primitive whose generic result the arguments do not name (Vec.splat).
	callRet sem.TypeID
	// tryBare: the call being dispatched returns its Ok payload without the Result variant (rt_d_try).
	tryBare    bool
	siteFn     *midir.Func
	valueSites map[valueSiteKey]valueSite
	boxFacts   map[*midir.Func]localFacts
	boxParams  *mir.BoxedParams
	// siteRt is the runtime type the OpCall at site carries for a downcast, 0 when its type is static.
	siteRt sem.TypeID
	// curFn/curInst track every instruction (not just calls, unlike site/siteFn), for Panic's Site.
	curFn   *midir.Func
	curInst *midir.Inst
	// stack is the active calls, innermost last; std/build reads the
	// nearest non-std caller from it as a step's provenance.
	stack []*midir.Func
	// frames stay on a panic, for the task boundary to sweep.
	frames           []*frame
	spare            []*frame
	pool             []*obj
	slab             []*obj
	sweepFault       *Panic
	inflight         *Panic
	outerDepth       int
	joinDepth        int
	closeDepth       int
	stepsLeft, depth int
	// cur is the running task and curLane its executor lane, for spawn and cancellation.
	cur     *task
	curLane int
	// pending holds releases this lane owes once it leaves the scheduler lock.
	pending []*obj
	// wakePending are driver hooks owed once the lane leaves the scheduler lock.
	wakePending []*wakeHook
	// closing is set while a driver's close runs.
	closing bool
	// cancelTicks counts instructions for the session's cancellation check;
	// the shared flag is read every cancelEvery ticks.
	cancelTicks int
	// branching holds the callbacks whose results the running primitives branch on (SecretSan).
	branching []*obj
	// witnessed memoizes Supports' answer for a requirement and a method of its name.
	witnessed map[[2]sem.EntityID]bool
	// trace is the SecretSan two-run trace, nil unless Options.Trace is set.
	trace *traceLog
	// allocScope is the active `allocator` blocks' stack for execution
	// outside a task on this lane; a task carries its own stack across lanes.
	allocScope *allocScopeStack
}

// ErrNoEntry is a program the VM was asked to run without an entry function; callers name the missing file instead of
// passing the VM's own wording on.
var ErrNoEntry = stderrors.New("vm: program has no entry")

// Run executes the program's entry and returns its exit code: 0, 1 for a
// main that fails with an Error, the code of an ExitError that reaches the
// entry or of `host.exit`, 2 for a panic.
func Run(prog *mir.Program, opts Options, out, errOut io.Writer) (int, error) {
	if prog.Entry == nil {
		return 1, ErrNoEntry
	}
	return runMachine(newMachine(prog, opts, out, errOut), prog, errOut)
}

func runMachine(m *Machine, prog *mir.Program, errOut io.Writer) (int, error) {
	var code int
	err := m.catch(func() {
		res := m.call(prog.Entry, nil)
		code = m.exitCode(res)
	})
	code, err = settleRun(code, err, errOut)
	if err != nil {
		return code, err
	}
	// Output the program could not write is a failed run, reported once here: print/eprint have no error channel.
	if f := m.writeFailureOf(); f != nil {
		fmt.Fprintf(errOut, "%s: write %s: %v\n", diag.Prefix("error"), f.stream, f.err)
		return 1, nil
	}
	return code, nil
}

func newMachine(prog *mir.Program, opts Options, out, errOut io.Writer) *Machine {
	m := &Machine{p: prog, r: prog.R, out: out, err: errOut, opts: opts, sh: newShared()}
	m.sh.cwd = absoluteCwd(opts.Cwd)
	if opts.Trace {
		m.trace = &traceLog{}
	}
	if !opts.Sandbox {
		prog.ContainsDropPanics()
	}
	m.registerAll()
	m.initGlobals(false)
	return m
}

// registerAll installs every host accelerator: the Go implementations that
// stand in for std bodies the VM cannot run (extern(C) hosts) or has no
// body for.
func (m *Machine) registerAll() {
	m.registerHost()
	m.registerShell()
	m.registerTask()
	m.registerBlocking()
	m.registerFFI()
	m.registerFFIHandle()
	m.registerMem()
	m.registerTime()
	m.registerSignal()
	m.registerBuild()
	m.registerNet()
	m.registerNetPoll()
	m.registerEntropy()
	m.registerMapSeed()
	m.registerError()
	m.registerExit()
	m.registerTextAccel()
	m.registerArrayAccel()
	m.registerMath()
	m.registerSha256()
	m.registerAes()
	m.indexHostByOp()
}

// catch turns the machine's aborts (raised with panic) into errors.
func (m *Machine) catch(f func()) (err error) {
	base := len(m.frames)
	defer func() {
		m.frames = m.frames[:min(base, len(m.frames))]
		if rec := recover(); rec != nil {
			switch e := rec.(type) {
			case *Panic, *Unsupported, *exitSignal:
				err = e.(error)
			default:
				panic(rec)
			}
		}
	}()
	f()
	return nil
}

func (m *Machine) abort(msg string) {
	m.throw(&Panic{Msg: msg, Site: m.abortSite()})
}

func (m *Machine) limitAbort(limit string) {
	what := cmp.Or(m.opts.SandboxWhat, "comptime block")
	m.throw(&Panic{Msg: what + " exceeded its " + limit, Site: m.abortSite(), Sandbox: true, Limit: limit})
}

func (m *Machine) abortSite() mir.Site {
	if m.curFn != nil && m.curInst != nil {
		return m.p.SiteAt(m.curFn, m.curInst.Node)
	}
	return mir.Site{}
}
