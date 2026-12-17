package vm

import "kigumi/internal/compiler/sem"

const maxChanCapacity = 1 << 40

const (
	chanStored = iota
	chanFull
	chanClosed
)

// chanState is shared by the Sender, the Receiver and their wait Futures; every field belongs to the scheduler lock.
type chanState struct {
	cap                                      int64
	queue                                    []*obj
	receiverTaken, receiverGone, sendersGone bool
	recvWaiters, sendWaiters                 []*chanWait
}

func chanReserve(c *chanState) int {
	if c.receiverGone {
		return chanClosed
	}
	if int64(len(c.queue)) >= c.cap {
		return chanFull
	}
	return chanStored
}

// chanPut takes over the reference v holds.
func (m *Machine) chanPut(c *chanState, v *obj) {
	c.queue = append(c.queue, v)
	m.wakeOne(&c.recvWaiters)
}

func (m *Machine) chanTake(c *chanState) *obj {
	v := c.queue[0]
	c.queue[0] = nil
	c.queue = c.queue[1:]
	if len(c.queue) == 0 {
		c.queue = nil
	}
	m.wakeOne(&c.sendWaiters)
	return v
}

func chanOf(h *obj) *chanState { return h.opaqueData().(*chanState) }

func (m *Machine) channelStd(key string, a0, a1 *obj) *obj {
	switch key {
	case "sync.openChannel":
		if a0.i < 1 || a0.i > maxChanCapacity {
			m.abort("a channel holds at most 1099511627776 values")
		}
		m.allocHeader()
		return mkOpaque("ChanSender", &chanState{cap: a0.i})
	case "sync.Sender.receiver":
		c := chanOf(a0)
		m.sh.sched.Lock()
		taken := c.receiverTaken
		c.receiverTaken = true
		m.chanUnlock()
		if taken {
			m.abort("this channel already has its receiver")
		}
		m.allocHeader()
		return mkOpaque("ChanReceiver", c)
	case "sync.Sender.store":
		c := chanOf(a0)
		m.sh.sched.Lock()
		outcome := chanReserve(c)
		if outcome == chanStored {
			m.chanPut(c, retain(a1))
		}
		m.chanUnlock()
		return mkInt(int64(outcome), m.numKind(sem.TyUsize))
	case "sync.Receiver.tryRecv":
		c := chanOf(a0)
		var v *obj
		m.sh.sched.Lock()
		if len(c.queue) > 0 {
			v = m.chanTake(c)
		}
		m.chanUnlock()
		if v == nil {
			return m.none()
		}
		return m.some(v)
	}
	return nil
}

func (m *Machine) closeSender(c *chanState) {
	m.sh.sched.Lock()
	c.sendersGone = true
	m.wakeAll(&c.recvWaiters)
	m.chanUnlock()
}

// closeReceiver reports whether v is a Receiver, and hands back its queued values for the drain to release outside the lock.
func (m *Machine) closeReceiver(v *obj) ([]*obj, bool) {
	if v.opaqueOp() != "ChanReceiver" {
		return nil, false
	}
	c := chanOf(v)
	m.sh.sched.Lock()
	c.receiverGone = true
	queue := c.queue
	c.queue = nil
	m.wakeAll(&c.sendWaiters)
	m.chanUnlock()
	return queue, true
}

// chanUnlock is the one way out of a channel's critical section.
func (m *Machine) chanUnlock() {
	m.sh.sched.Unlock()
	m.flushWakes()
}
