package vm

import (
	"strings"
	"sync/atomic"
	"testing"
)

// A scheduler critical section that wakes waiters of two drivers must keep
// both hooks, and the same hook must be queued only once.
func TestPendingWakesKeepEveryDriverHookOnce(t *testing.T) {
	t.Parallel()
	m := &Machine{sh: newShared()}
	other := &Machine{}
	makeDriver := func() (*executor, *wakeHook) {
		ex := m.newExecutor(0)
		w := &wakeHook{}
		w.refs.Store(1)
		d := &driver{ex: ex, wake: w, owner: other}
		ex.driver = d
		return ex, w
	}
	ex1, w1 := makeDriver()
	ex2, w2 := makeDriver()
	m.noteWake(ex1)
	m.noteWake(ex1)
	m.noteWake(ex2)
	if len(m.wakePending) != 2 || m.wakePending[0] != w1 || m.wakePending[1] != w2 {
		t.Fatalf("pending wakes = %v, want both distinct hooks once", m.wakePending)
	}
	if w1.refs.Load() != 2 || w2.refs.Load() != 2 {
		t.Fatalf("hook refs = %d, %d, want one notification ref each on top of the driver's", w1.refs.Load(), w2.refs.Load())
	}
	m.flushWakes()
	if len(m.wakePending) != 0 {
		t.Fatalf("pending wakes left: %v", m.wakePending)
	}
	if w1.refs.Load() != 1 || w2.refs.Load() != 1 {
		t.Fatalf("hook refs after flush = %d, %d, want the driver's reference only", w1.refs.Load(), w2.refs.Load())
	}
}

func TestWakerRefcountReleasesHookOnlyOnLastDrop(t *testing.T) {
	t.Parallel()
	m := &Machine{sh: newShared()}
	hook := mkStr([]byte("hook"))
	w := &wakeHook{}
	w.hook.Store(hook)
	w.refs.Store(1)
	m.wakerRef(w)
	m.wakerUnref(w)
	if w.hook.Load() == nil || hook.k == kFree {
		t.Fatal("dropping a Waker freed the hook while the driver still held it")
	}
	m.wakerUnref(w)
	if w.hook.Load() != nil || hook.k != kFree {
		t.Fatalf("last ref left hook=%v kind=%v, want the hook released", w.hook.Load(), hook.k)
	}
}

func TestDropDriverTimeoutDetachesAndCloses(t *testing.T) {
	t.Parallel()
	m := &Machine{sh: newShared()}
	ex := m.newExecutor(0)
	root := &task{ex: ex, inert: true, state: taskSuspended}
	root.kids = []*task{{ex: ex, state: taskCompleted}}
	root.openKids = 1
	w := &wakeHook{}
	w.refs.Store(1)
	d := &driver{root: root, ex: ex, wake: w, owner: m}
	ex.driver = d
	var rec any
	func() {
		defer func() { rec = recover() }()
		m.dropDriver(d)
	}()
	p, ok := rec.(*Panic)
	if !ok || !strings.Contains(p.Msg, "did not end") {
		t.Fatalf("recover = %v, want the timeout panic", rec)
	}
	if ex.driver != nil || !d.closed {
		t.Fatalf("timed-out driver left attached: ex.driver=%v closed=%v", ex.driver, d.closed)
	}
	if w.refs.Load() != 0 {
		t.Fatalf("wake refs = %d, want 0 after driver drop", w.refs.Load())
	}
}

func TestAllocatorScopeIsPerTaskAndPopsFromItsOwner(t *testing.T) {
	t.Parallel()
	m := &Machine{sh: newShared()}
	taskA := &task{}
	taskB := &task{}
	rootA := func() *arenaState {
		m.cur = taskA
		return m.currentArena()
	}()
	m.cur = taskB
	rootB := m.currentArena()
	if rootA == rootB {
		t.Fatal("two tasks share one root arena")
	}

	arena := &arenaState{}
	handle := mkOpaque("AllocatorHandle", arena)
	scope := mkOpaque("AllocatorScope", retain(handle))
	m.cur = taskA
	guard := m.builtin("alloc.push", []*obj{scope})
	if got := m.currentArena(); got != arena {
		t.Fatal("task A did not see its pushed allocator scope")
	}
	m.cur = taskB
	if got := m.currentArena(); got == arena {
		t.Fatal("task B saw task A's allocator scope")
	}
	m.cur = taskA
	m.release(guard)
	if n := len(taskA.allocScope.arenas); n != 0 {
		t.Fatalf("task A still has %d scope entries after guard drop", n)
	}
	m.release(scope)

	m.allocScope = &allocScopeStack{}
	if lane := m.lane(); lane.allocScope != nil {
		t.Fatal("lane() copied the host lane's allocator scope into a worker/offload lane")
	}
}

func TestAbandonedBlockingJobReleasesResultAndLinger(t *testing.T) {
	t.Parallel()
	m := &Machine{sh: newShared()}
	w := &wakeHook{}
	w.refs.Store(1)
	job := &blockJob{abandoned: true, linger: m.wakerRef(w), fin: make(chan struct{})}
	w.lingering.Add(1)
	result := mkStr([]byte("result"))
	m.finishBlocking(job, result, nil)
	if result.k != kFree {
		t.Fatalf("abandoned result kind = %v, want freed", result.k)
	}
	if job.result != nil {
		t.Fatalf("abandoned job kept result %v", job.result)
	}
	if w.lingering.Load() != 0 {
		t.Fatalf("lingering = %d, want 0", w.lingering.Load())
	}
	if w.refs.Load() != 1 {
		t.Fatalf("linger ref still held: refs = %d", w.refs.Load())
	}
	select {
	case <-job.fin:
	default:
		t.Fatal("abandoned job did not close fin")
	}
}

func TestPollJobClearsJobBeforeRethrowing(t *testing.T) {
	t.Parallel()
	m := &Machine{sh: newShared()}
	job := &blockJob{done: true, failure: &Panic{Msg: "boom"}, fin: make(chan struct{})}
	fu := &future{job: job}
	var rec any
	func() {
		defer func() { rec = recover() }()
		m.pollJob(fu)
	}()
	if p, ok := rec.(*Panic); !ok || p.Msg != "boom" {
		t.Fatalf("recover = %v, want boom", rec)
	}
	if fu.job != nil || job.failure != nil {
		t.Fatalf("failed job stayed attached: fu.job=%v failure=%v", fu.job, job.failure)
	}
}

func TestFreeFutureReleasesPoolAdmissionBeforeFailedJobPanic(t *testing.T) {
	t.Parallel()
	m := &Machine{sh: newShared()}
	poolData := &blockingPool{capacity: 1}
	poolData.inFlight.Store(1)
	pool := mkOpaque("BlockingPool", poolData)
	fin := make(chan struct{})
	close(fin)
	fu := &future{
		job:  &blockJob{done: true, failure: &Panic{Msg: "boom"}, fin: fin},
		pool: pool,
	}
	var rec any
	func() {
		defer func() { rec = recover() }()
		m.freeFuture(fu)
	}()
	if p, ok := rec.(*Panic); !ok || p.Msg != "boom" {
		t.Fatalf("recover = %v, want boom", rec)
	}
	if got := poolData.inFlight.Load(); got != 0 {
		t.Fatalf("inFlight = %d, want admission released before the panic", got)
	}
	if fu.pool != nil {
		t.Fatalf("future kept pool %v after free", fu.pool)
	}
}

func TestPackedExpansionChargesSandboxMemory(t *testing.T) {
	m := &Machine{sh: newShared(), opts: Options{Sandbox: true, MemoryLimit: 600}}
	a := m.pack(mkFixed(fixedInts(packMin)))
	defer func() {
		r := recover()
		p, ok := r.(*Panic)
		if !ok || !p.Sandbox || !strings.Contains(p.Msg, "memory limit") {
			t.Fatalf("recover = %v, want the sandbox memory-limit panic", r)
		}
	}()
	deref(a)
}

func TestPackedIterAtRefInflatesOnceAndReusesElement(t *testing.T) {
	t.Parallel()
	m := &Machine{sh: newShared()}
	items := make([]*obj, packMin)
	for i := range items {
		items[i] = mkFloat(float64(i), 0)
	}
	a := m.pack(mkFixed(items))
	v1 := m.builtin("iter.at_ref", []*obj{a, mkInt(3, 0)})
	if a.isPacked() {
		t.Fatal("iter.at_ref left the fixed array packed")
	}
	v2 := m.builtin("iter.at_ref", []*obj{a, mkInt(3, 0)})
	if v1 != v2 || v1 != a.fields[3] {
		t.Fatal("iter.at_ref allocated a fresh scalar instead of returning the stored element")
	}
	m.release(a)
}

func TestWithAddressPanicReleasesSlotAndRetainedValue(t *testing.T) {
	t.Parallel()
	m := &Machine{sh: newShared(), host: map[string]hostFn{}}
	m.registerFFI()
	val := mkInt(1<<20, 0)
	cell := mkCell(val)
	closure := newObj(kClosure) // cfn nil: invoking it panics inside callValue
	var rec any
	func() {
		defer func() { rec = recover() }()
		m.host["ffi.withAddress"](m, 0, []*obj{cell, closure})
	}()
	if rec == nil {
		t.Fatal("withAddress with an uncallable callback did not panic")
	}
	if got := atomic.LoadInt32(&val.rc); got != 1 {
		t.Fatalf("value rc = %d after callback panic, want 1 (the cell's reference only)", got)
	}
	if slot := m.sh.cvalues[0]; slot != nil {
		t.Fatalf("CValue slot kept %v after callback panic", slot)
	}
	m.release(cell)
	if val.k != kFree {
		t.Fatalf("cell release left value kind %v; a retained callback reference leaked", val.k)
	}
}

func TestDiscardShellDoesNotReleaseAliasedFields(t *testing.T) {
	TrackLive(true)
	defer TrackLive(false)
	m := &Machine{sh: newShared()}
	alias := mkInt(1<<20, 0)
	shell := mkFixed([]*obj{alias})
	if LiveObjects() != 2 {
		t.Fatalf("live objects = %d, want alias and shell", LiveObjects())
	}
	m.discardShell(shell)
	if shell.k != kFree {
		t.Fatalf("shell kind = %v, want freed", shell.k)
	}
	if alias.k != kInt {
		t.Fatalf("alias kind = %v, discard released an untouched alias", alias.k)
	}
	if got := LiveObjects(); got != 1 {
		t.Fatalf("live objects = %d, want only the alias", got)
	}
	m.release(alias)
	if got := LiveObjects(); got != 0 {
		t.Fatalf("live objects after alias release = %d, want 0", got)
	}
}
