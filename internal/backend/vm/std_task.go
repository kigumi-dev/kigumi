package vm

import "kigumi/internal/compiler/sem"

func (m *Machine) executorOf(v *obj) *executor {
	d := m.deref(v)
	ex, ok := d.opaqueData().(*executor)
	if d.k != kOpaque || !ok {
		m.abort("value is not an Executor")
	}
	return ex
}

func (m *Machine) taskOf(v *obj) *task {
	d := m.deref(v)
	t, ok := d.opaqueData().(*task)
	if d.k != kOpaque || !ok {
		m.abort("value is not a Task")
	}
	return t
}

// A thread pool is bounded and root-owned; a sandboxed run (comptime, build
// program) has no place to own one.
func (m *Machine) threadPool(workers int64) *obj {
	if m.opts.Sandbox {
		m.abort("a thread pool executor is not available here")
	}
	if workers < 1 {
		m.abort("a thread pool executor needs at least one worker")
	}
	if workers > 256 {
		m.abort("a thread pool executor is bounded to 256 workers")
	}
	e := m.newExecutor(int(workers))
	m.startWorkers(e)
	m.allocHeader()
	return mkOpaque("Executor", e)
}

func (m *Machine) registerTask() {
	h := m.host
	h["task.currentThreadExecutor"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		m.allocHeader()
		return mkOpaque("Executor", m.newExecutor(0))
	}
	h["task.threadPoolExecutor"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		return m.threadPool(m.deref(a[0]).i)
	}
	h["task.Executor.handoff"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		return m.handoffTask(m.executorOf(a[0]), retain(m.deref(a[1])))
	}
	h["task.Executor.runToCompletion"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		return m.runToCompletion(m.executorOf(a[0]), retain(m.deref(a[1])))
	}
	h["task.spawn"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		return m.spawnTask(retain(m.deref(a[0])))
	}
	h["task.Task.cancel"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		m.requestCancel(m.taskOf(a[0]))
		return unitObj
	}
	h["task.yieldNow"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		m.allocHeader()
		return mkOpaque("Future", &future{yield: 1})
	}
	h["task.waitAny"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		m.allocHeader()
		return mkOpaque("Future", &future{anyOf: &anyWait{tasks: retain(m.deref(a[0]))}})
	}
	h["task.sleepFuture"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		m.allocHeader()
		return mkOpaque("Future", &future{sleep: &sleepWait{at: m.deref(a[0]).i}})
	}
	h["task.Executor.driver"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		return m.newDriver(m.executorOf(a[0]), retain(m.deref(a[1])))
	}
	h["task.Driver.spawn"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		m.driverSpawn(m.driverOf(a[0]), retain(m.deref(a[1])))
		return unitObj
	}
	h["task.Driver.pollCode"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		return mkInt(m.driverPoll(m.driverOf(a[0])), m.numKind(m.retType(fn)))
	}
	h["task.Driver.nextDeadlineNs"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		return mkInt(m.driverNextDeadline(m.driverOf(a[0])), m.numKind(m.retType(fn)))
	}
	h["task.Driver.closeOpen"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		return mkInt(m.driverClose(m.driverOf(a[0]), m.deref(a[1]).i), m.numKind(m.retType(fn)))
	}
	h["task.Driver.waker"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		m.allocHeader()
		return mkOpaque("Waker", m.wakerRef(m.driverOf(a[0]).wake))
	}
	h["task.Waker.wake"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		m.wakerWake(m.deref(a[0]).opaqueData().(*wakeHook))
		return unitObj
	}
	h["sync.Sender.sendWait"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		return m.chanWaitFuture(a[0], a[1], false)
	}
	h["sync.Receiver.recvWait"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		return m.chanWaitFuture(a[0], nil, true)
	}
	h["task.cancelRequested"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		return mkBool(m.cur != nil && m.cur.cancelReq.Load())
	}
}
