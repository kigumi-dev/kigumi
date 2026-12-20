package vm

// chanWait is a send or receive Future; value is the send still owed, nil once stored or dropped.
type chanWait struct {
	ch      *chanState
	value   *obj
	recv    bool
	task    *task
	waiters *[]*chanWait
	// signaled marks a wake that was not yet taken: a wait dropped in that state passes it on.
	signaled bool
}

func (c *chanState) waiters(recv bool) *[]*chanWait {
	if recv {
		return &c.recvWaiters
	}
	return &c.sendWaiters
}

func (w *chanWait) link(t *task) {
	w.task = t
	w.waiters = w.ch.waiters(w.recv)
	*w.waiters = append(*w.waiters, w)
}

func (w *chanWait) first() bool {
	list := *w.ch.waiters(w.recv)
	return len(list) == 0 || list[0] == w
}

func (w *chanWait) unlink() {
	if w.waiters == nil {
		return
	}
	list := *w.waiters
	for i, x := range list {
		if x == w {
			*w.waiters = append(list[:i], list[i+1:]...)
			list[len(list)-1] = nil
			break
		}
	}
	w.waiters, w.task = nil, nil
}

func (m *Machine) wakeWaiter(w *chanWait) {
	m.wake(w.task)
	w.signaled = true
}

// wakeOne gives a freed slot or a stored value to the first waiter alone.
func (m *Machine) wakeOne(list *[]*chanWait) {
	for _, w := range *list {
		if !w.signaled {
			m.wakeWaiter(w)
			return
		}
	}
}

func (m *Machine) wakeAll(list *[]*chanWait) {
	for _, w := range *list {
		m.wakeWaiter(w)
	}
}

func (m *Machine) chanWaitFuture(h, v *obj, recv bool) *obj {
	m.allocHeader()
	w := &chanWait{ch: chanOf(m.deref(h)), recv: recv}
	if v != nil {
		w.value = retain(m.deref(v))
	}
	return mkOpaque("Future", &future{chanWait: w})
}

// pollChanWait registers under the lock a store or a close takes, so neither is missed.
func (m *Machine) pollChanWait(fu *future) (*obj, polled) {
	if m.cur == nil {
		m.abort("a channel wait needs a running task")
	}
	w := fu.chanWait
	c := w.ch
	var taken, back *obj
	var again bool
	m.sh.sched.Lock()
	w.signaled = false
	switch {
	case w.recv && c.receiverGone, w.recv && len(c.queue) == 0 && c.sendersGone:
	case w.recv && len(c.queue) > 0 && w.first():
		taken = m.chanTake(c)
	case !w.recv && c.receiverGone:
		back, w.value = w.value, nil
	case !w.recv && w.first() && chanReserve(c) == chanStored:
		m.chanPut(c, w.value)
		w.value = nil
	default:
		again = true
	}
	if again {
		if w.waiters == nil {
			w.link(m.cur)
		}
	} else {
		w.unlink()
		if w.recv && len(c.queue) > 0 || !w.recv && chanReserve(c) == chanStored {
			m.wakeOne(c.waiters(w.recv))
		}
	}
	m.chanUnlock()
	if again {
		return nil, pending
	}
	fu.done = true
	switch {
	case taken != nil:
		return m.some(taken), ready
	case back != nil:
		return m.some(back), ready
	}
	return m.none(), ready
}

func (m *Machine) freeChanWait(fu *future) {
	w := fu.chanWait
	fu.chanWait = nil
	m.sh.sched.Lock()
	passWake := w.signaled || w.first()
	w.unlink()
	if passWake {
		m.wakeOne(w.ch.waiters(w.recv))
	}
	m.chanUnlock()
	m.release(w.value)
	w.value = nil
}
