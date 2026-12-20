package vm

import (
	"math"
	"sync/atomic"
)

const driverCloseNs = 5_000_000_000

// The hook of a driver; the driver, each Waker and each queued wake share a
// counted reference, and wake is a no-op once it closed.
type wakeHook struct {
	hook   atomic.Pointer[obj]
	closed atomic.Bool
	// refs counts the driver, each Waker handle, pending wake notifications
	// and abandoned jobs that still reach the hook; the last drop releases hook.
	refs atomic.Int32
	// lingering counts abandoned blocking jobs; the driver cannot finish while any runs.
	lingering atomic.Int32
}

// root is never polled; it is the parent of every child, so a panic cancels the siblings.
type driver struct {
	root    *task
	ex      *executor
	wake    *wakeHook
	polling bool
	closed  bool
	epoch   uint64
	// owner is the lane of the host loop; a wake from any other lane must call the hook.
	owner *Machine
}

func (e *executor) peek(lane int) *task {
	if q := e.lane[lane].q; len(q) > 0 {
		return q[0]
	}
	return nil
}

func (m *Machine) driverOf(v *obj) *driver {
	d := m.deref(v)
	dr, ok := d.opaqueData().(*driver)
	if d.k != kOpaque || !ok {
		m.abort("value is not a Driver")
	}
	return dr
}

func (m *Machine) newDriver(ex *executor, hook *obj) *obj {
	if m.cur != nil {
		m.release(hook)
		m.abort("`Executor.driver` cannot run inside a task")
	}
	if ex.workers > 0 {
		m.release(hook)
		m.abort("a driver needs a `currentThreadExecutor`; the tasks of a pool run on its worker threads, out of the host loop's reach")
	}
	m.sh.sched.Lock()
	if ex.driving || ex.driver != nil {
		has := ex.driver != nil
		m.sh.sched.Unlock()
		m.release(hook)
		if has {
			m.abort("this executor already has a driver; one driver serves a whole host loop, so share it between windows or use another executor")
		}
		m.abort("this executor is already running a task tree")
	}
	w := &wakeHook{}
	w.hook.Store(hook)
	w.refs.Store(1)
	d := &driver{root: &task{ex: ex, inert: true, state: taskSuspended}, ex: ex, wake: w, owner: m}
	ex.driver = d
	m.sh.sched.Unlock()
	m.allocHeader()
	return mkOpaque("Driver", d)
}

func (m *Machine) driverGuard(d *driver, reentered string) {
	if m.cur != nil {
		m.abort("a driver is polled by its host loop, not by a task")
	}
	if reentered != "" && d.polling {
		m.abort(reentered)
	}
}

func (m *Machine) driverSpawn(d *driver, fut *obj) {
	m.driverGuard(d, "")
	if d.closed {
		m.abort("this driver is closed")
	}
	m.allocHeader()
	m.sh.sched.Lock()
	root := d.root
	if root.closing || root.cancelReq.Load() {
		m.sh.sched.Unlock()
		m.abort("this driver is closing and takes no new task")
	}
	t := &task{fut: fut, ex: d.ex, pex: d.ex, parent: root, detached: true}
	root.addKid(t)
	d.ex.live++
	d.ex.push(t)
	m.sh.sched.Unlock()
}

// Once every child has ended the first fault reaches the host, and the driver is spent.
func (m *Machine) finishDriver(d *driver) *Panic {
	root := d.root
	m.inheritFault(root)
	for _, k := range root.kids {
		if k != nil {
			m.endTask(k)
		}
	}
	root.kids = nil
	d.closed = true
	d.ex.driver = nil
	d.wake.closed.Store(true)
	if root.ending == taskFaulted {
		return root.fault
	}
	return nil
}

func (m *Machine) runDriven(d *driver, t *task) {
	d.ex.running++
	m.sh.sched.Unlock()
	m.runTask(t, 0)
	m.sh.sched.Lock()
	d.ex.running--
}

// driverPoll returns 0 for Ready, 1 for Stalled and 2 for Done.
func (m *Machine) driverPoll(d *driver) int64 {
	m.driverGuard(d, "`Driver.poll` cannot be called from inside itself")
	if d.closed {
		return 2
	}
	d.polling = true
	d.epoch++
	defer func() { d.polling = false }()
	e, root := d.ex, d.root
	state := int64(0)
	m.sh.sched.Lock()
	for {
		m.fireTimers(e)
		t := e.peek(0)
		if t == nil {
			state = 2
			if root.openKids > 0 || d.wake.lingering.Load() > 0 {
				state = 1
			}
			break
		}
		if t.ranEpoch == d.epoch {
			break
		}
		e.take(0)
		t.ranEpoch = d.epoch
		m.runDriven(d, t)
	}
	var fault *Panic
	if root.openKids == 0 && d.wake.lingering.Load() == 0 && root.cancelReq.Load() {
		fault = m.finishDriver(d)
	}
	m.sh.sched.Unlock()
	m.flushReleases()
	if fault != nil {
		m.throw(fault)
	}
	if d.closed {
		return 2
	}
	return state
}

func (m *Machine) driverNextDeadline(d *driver) int64 {
	m.sh.sched.Lock()
	defer m.sh.sched.Unlock()
	if len(d.ex.timers) == 0 {
		return -1
	}
	return d.ex.timers[0].at
}

func (m *Machine) driverClose(d *driver, limit int64) int64 {
	m.driverGuard(d, "`Driver.close` cannot be called from inside `poll`")
	return m.driverCloseWithin(d, max(limit, 0))
}

// driverCloseWithin returns the tasks still running after limit ns; 0 means closed.
func (m *Machine) driverCloseWithin(d *driver, limit int64) int64 {
	if d.closed {
		return 0
	}
	until := int64(-1)
	if now := monoNanos(); limit <= math.MaxInt64-now {
		until = now + limit
	}
	e, root := d.ex, d.root
	d.polling = true
	prevClosing := m.closing
	m.closing = true
	defer func() { d.polling, m.closing = false, prevClosing }()
	m.sh.sched.Lock()
	root.closing = true
	m.cancelLocked(root)
	m.cancelKids(root)
	for root.openKids > 0 || d.wake.lingering.Load() > 0 {
		now := monoNanos()
		if until >= 0 && now >= until {
			break
		}
		m.fireTimers(e)
		if t := e.take(0); t != nil {
			m.runDriven(d, t)
			continue
		}
		// A job left behind ends without telling the executor, so it is polled for.
		waitTo, lingering := until, d.wake.lingering.Load() > 0
		if lingering && (until < 0 || now+5_000_000 < until) {
			waitTo = now + 5_000_000
		}
		if !m.idleWait(e, e.external > 0 || lingering, waitTo) {
			break
		}
	}
	open := int64(root.openKids) + int64(d.wake.lingering.Load())
	var fault *Panic
	if open == 0 {
		fault = m.finishDriver(d)
	}
	m.sh.sched.Unlock()
	m.flushReleases()
	if fault != nil {
		m.throw(fault)
	}
	return open
}

// A drop cannot return an error, so a close that fails here panics.
func (m *Machine) dropDriver(d *driver) {
	open := m.driverCloseWithin(d, driverCloseNs)
	d.wake.closed.Store(true)
	if open > 0 {
		m.sh.sched.Lock()
		if d.ex.driver == d {
			d.ex.driver = nil
		}
		d.closed = true
		m.sh.sched.Unlock()
	}
	m.wakerUnref(d.wake)
	if open > 0 {
		m.abort("a driver went out of scope with tasks that did not end after being cancelled")
	}
}

// wakerRef adds a counted reference to a driver's wake hook.
func (m *Machine) wakerRef(w *wakeHook) *wakeHook {
	if w != nil {
		w.refs.Add(1)
	}
	return w
}

// wakerUnref drops one reference; the last releases the hook.
func (m *Machine) wakerUnref(w *wakeHook) {
	if w == nil {
		return
	}
	if w.refs.Add(-1) == 0 {
		m.release(w.hook.Swap(nil))
	}
}

func (m *Machine) wakerWake(w *wakeHook) {
	if w == nil || w.closed.Load() {
		return
	}
	hook := w.hook.Load()
	if hook == nil {
		return
	}
	m.release(m.callValue(hook, nil))
}

// noteWake runs under sched; every distinct hook runs once the lock is released, in flushWakes.
func (m *Machine) noteWake(e *executor) {
	if d := e.driver; d != nil && d.owner != m && !d.closed {
		for _, w := range m.wakePending {
			if w == d.wake {
				return
			}
		}
		m.wakePending = append(m.wakePending, m.wakerRef(d.wake))
	}
}

func (m *Machine) flushWakes() {
	for len(m.wakePending) > 0 {
		pending := m.wakePending
		m.wakePending = nil
		for _, w := range pending {
			m.wakerWake(w)
			m.wakerUnref(w)
		}
	}
}
