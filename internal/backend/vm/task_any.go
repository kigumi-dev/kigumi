package vm

import "kigumi/internal/compiler/sem"

// anyWait is a task.waitAny Future: waiter is the task linked as waiter on every one of tasks while it is suspended.
type anyWait struct {
	tasks  *obj
	waiter *task
}

func (a *anyWait) task(i int) *task {
	d := deref(a.tasks.fields[i])
	if d == nil || d.k != kOpaque {
		return nil
	}
	t, _ := d.opaqueData().(*task)
	return t
}

// link and unlink run under sched; unlink also clears tasks a completion already unlinked.
func (a *anyWait) link(w *task) {
	for i := range a.tasks.fields {
		if t := a.task(i); t != nil {
			t.waiter = w
		}
	}
	a.waiter = w
	w.awaitingAny = a
}

func (a *anyWait) unlink() {
	w := a.waiter
	if w == nil {
		return
	}
	for i := range a.tasks.fields {
		if t := a.task(i); t != nil && t.waiter == w {
			t.waiter = nil
		}
	}
	if w.awaitingAny == a {
		w.awaitingAny = nil
	}
	a.waiter = nil
}

// pollAny links the waiter before reading the states, so a racing completion is still seen; among finished tasks the lowest index wins.
func (m *Machine) pollAny(fu *future) (*obj, polled) {
	if m.cur == nil {
		m.abort("task.waitAny needs a running task")
	}
	a := fu.anyOf
	if len(a.tasks.fields) == 0 {
		m.abort("task.waitAny needs at least one task")
	}
	m.sh.sched.Lock()
	defer m.sh.sched.Unlock()
	a.unlink()
	a.link(m.cur)
	for i := range a.tasks.fields {
		if t := a.task(i); t != nil && t.terminal() {
			a.unlink()
			fu.done = true
			return mkInt(int64(i), m.numKind(sem.TyUsize)), ready
		}
	}
	return nil, pending
}
