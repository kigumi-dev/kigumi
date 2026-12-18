package vm

import (
	"sync"
	"sync/atomic"
)

// mutexState is a sync.Mutex's state, shared by every copy of the handle; cell is lent as `&mut T` to the closure holding mu.
// owner is the lane holding mu; only that lane stores itself, so reading itself back means it already holds the lock.
type mutexState struct {
	mu    sync.Mutex
	owner atomic.Pointer[Machine]
	cell  *obj
}

func (m *Machine) syncStd(key string, a0, a1 *obj) *obj {
	switch key {
	case "sync.Mutex.tryNew":
		if m.planRefused(key) {
			return m.allocError()
		}
		return m.okPlanned(key, mkOpaque("Mutex", &mutexState{cell: mkCell(retain(a0))}))
	case "sync.Mutex.withLockIfAvailable":
		s := m.mutexEnter(a0)
		if !s.mu.TryLock() {
			return m.none()
		}
		return m.some(m.mutexRun(s, a1))
	case "sync.Mutex.withLock":
		s := m.mutexEnter(a0)
		s.mu.Lock()
		return m.mutexRun(s, a1)
	case "sync.Mutex.replace":
		s := m.mutexEnter(a0)
		s.mu.Lock()
		old := s.cell.inner
		s.cell.inner = retain(a1)
		s.mu.Unlock()
		return old
	case "sync.Mutex.isHeldByCurrentThread":
		return mkBool(a0.opaqueData().(*mutexState).owner.Load() == m)
	}
	return m.channelStd(key, a0, a1)
}

func (m *Machine) mutexEnter(h *obj) *mutexState {
	s := h.opaqueData().(*mutexState)
	if s.owner.Load() == m {
		m.abort("sync.Mutex is not reentrant: this thread already holds the lock")
	}
	return s
}

func (m *Machine) mutexRun(s *mutexState, f *obj) *obj {
	s.owner.Store(m)
	defer func() {
		s.owner.Store(nil)
		s.mu.Unlock()
	}()
	return m.callValueLent(f, []*obj{s.cell})
}
