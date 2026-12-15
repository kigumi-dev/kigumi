package vm

import "time"

type timerEntry struct {
	at  int64
	seq uint64
	t   *task
}

type sleepWait struct{ at int64 }

// monoNanos is the clock of std/time's Instant on the VM.
func monoNanos() int64 { return time.Since(timeMonotonicStart).Nanoseconds() }

func timerBefore(a, b timerEntry) bool { return a.at < b.at || a.at == b.at && a.seq < b.seq }

func (e *executor) timerPlace(i int, v timerEntry) {
	e.timers[i] = v
	v.t.timerIx = i
}

func (e *executor) timerUp(i int) {
	v := e.timers[i]
	for i > 0 && timerBefore(v, e.timers[(i-1)/2]) {
		e.timerPlace(i, e.timers[(i-1)/2])
		i = (i - 1) / 2
	}
	e.timerPlace(i, v)
}

func (e *executor) timerDown(i int) {
	v := e.timers[i]
	for {
		c := 2*i + 1
		if c >= len(e.timers) {
			break
		}
		if c+1 < len(e.timers) && timerBefore(e.timers[c+1], e.timers[c]) {
			c++
		}
		if !timerBefore(e.timers[c], v) {
			break
		}
		e.timerPlace(i, e.timers[c])
		i = c
	}
	e.timerPlace(i, v)
}

func (e *executor) addTimer(t *task, at int64) {
	if t.timed {
		return
	}
	t.timed = true
	e.timerSeq++
	e.timers = append(e.timers, timerEntry{at, e.timerSeq, t})
	t.timerIx = len(e.timers) - 1
	e.timerUp(t.timerIx)
}

func (e *executor) removeTimerAt(i int) {
	e.timers[i].t.timed = false
	last := e.timers[len(e.timers)-1]
	e.timers = e.timers[:len(e.timers)-1]
	if i == len(e.timers) {
		return
	}
	e.timerPlace(i, last)
	e.timerUp(i)
	e.timerDown(last.t.timerIx)
}

func (e *executor) dropTimer(t *task) {
	if t.timed {
		e.removeTimerAt(t.timerIx)
	}
}

func (m *Machine) fireTimers(e *executor) {
	if len(e.timers) == 0 {
		return
	}
	now := monoNanos()
	for len(e.timers) > 0 && e.timers[0].at <= now {
		t := e.timers[0].t
		e.removeTimerAt(0)
		m.wake(t)
	}
}

func (m *Machine) idleWait(e *executor, busy bool, until int64) bool {
	target := int64(-1)
	if len(e.timers) > 0 {
		target = e.timers[0].at
	}
	if target < 0 && !busy {
		return false
	}
	if until >= 0 && (target < 0 || until < target) {
		target = until
	}
	if target < 0 {
		e.cv.Wait()
		return true
	}
	rem := target - monoNanos()
	if rem <= 0 {
		return true
	}
	wake := time.AfterFunc(time.Duration(rem), func() {
		m.sh.sched.Lock()
		e.cv.Broadcast()
		m.sh.sched.Unlock()
	})
	e.cv.Wait()
	wake.Stop()
	return true
}

func (m *Machine) pollSleep(fu *future) (*obj, polled) {
	if m.cur == nil {
		m.abort("`task.sleepUntil` needs a running task")
	}
	m.sh.sched.Lock()
	defer m.sh.sched.Unlock()
	if monoNanos() >= fu.sleep.at {
		m.cur.ex.dropTimer(m.cur)
		fu.done = true
		return unitObj, ready
	}
	m.cur.ex.addTimer(m.cur, fu.sleep.at)
	return nil, pending
}
