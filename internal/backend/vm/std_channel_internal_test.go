package vm

import "testing"

func TestChannelCapacityKeeps64Bits(t *testing.T) {
	for _, capacity := range []int64{1 << 31, 1 << 32, maxChanCapacity} {
		m := &Machine{sh: newShared()}
		sender := m.channelStd("sync.openChannel", mkInt(capacity, 64), nil)
		c := chanOf(sender)
		if got := chanReserve(c); got != chanStored {
			t.Fatalf("capacity %d: empty channel returned %d", capacity, got)
		}
		c.queue = []*obj{unitObj}
		if got := chanReserve(c); got != chanStored {
			t.Fatalf("capacity %d: one value filled the channel", capacity)
		}
		m.release(sender)
	}
}

func TestChannelWaitKeepsArrivalOrderUntilCompletion(t *testing.T) {
	m := &Machine{sh: newShared()}
	c := &chanState{cap: 2}
	a := &chanWait{ch: c}
	b := &chanWait{ch: c}
	a.link(&task{state: taskRunning})
	b.link(&task{state: taskRunning})
	m.wakeOne(&c.sendWaiters)
	m.wakeOne(&c.sendWaiters)
	if !a.signaled || !b.signaled || !a.first() || b.first() {
		t.Fatal("wake changed arrival order")
	}
	b.signaled = false
	if b.first() {
		t.Fatal("reverse poll passed earlier waiter")
	}
	m.freeChanWait(&future{chanWait: a})
	if !b.first() || !b.signaled {
		t.Fatal("cancelled first waiter did not pass wake")
	}
	m.freeChanWait(&future{chanWait: b})
	if len(c.sendWaiters) != 0 {
		t.Fatal("cancelled waiters remained registered")
	}
}

func TestChannelCloseKeepsWaitersUntilTheyFinish(t *testing.T) {
	m := &Machine{sh: newShared()}
	c := &chanState{cap: 2}
	a := &chanWait{ch: c, recv: true}
	b := &chanWait{ch: c, recv: true}
	a.link(&task{state: taskRunning})
	b.link(&task{state: taskRunning})
	m.closeSender(c)
	if !a.signaled || !b.signaled || len(c.recvWaiters) != 2 {
		t.Fatal("close did not wake registered receivers")
	}
	m.freeChanWait(&future{chanWait: b})
	m.freeChanWait(&future{chanWait: a})
	if len(c.recvWaiters) != 0 {
		t.Fatal("finished receivers remained registered")
	}
}
