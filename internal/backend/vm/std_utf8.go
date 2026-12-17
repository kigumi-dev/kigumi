package vm

type utf8Lease struct {
	handle int64
	users  int
}

func (m *Machine) borrowUTF8(v *obj) int64 {
	m.sh.store.Lock()
	defer m.sh.store.Unlock()
	lease := m.sh.utf8Leases[v]
	if lease.users == 0 {
		if n := len(m.sh.utf8Free); n > 0 {
			lease.handle = m.sh.utf8Free[n-1]
			m.sh.utf8Free = m.sh.utf8Free[:n-1]
			m.sh.cvalues[lease.handle-1] = retain(v)
		} else {
			m.sh.cvalues = append(m.sh.cvalues, retain(v))
			lease.handle = int64(len(m.sh.cvalues))
		}
		if m.sh.utf8Leases == nil {
			m.sh.utf8Leases = map[*obj]utf8Lease{}
		}
	}
	lease.users++
	m.sh.utf8Leases[v] = lease
	return lease.handle
}

func (m *Machine) releaseUTF8(v *obj) {
	m.sh.store.Lock()
	lease := m.sh.utf8Leases[v]
	lease.users--
	if lease.users > 0 {
		m.sh.utf8Leases[v] = lease
		m.sh.store.Unlock()
		return
	}
	delete(m.sh.utf8Leases, v)
	held := m.sh.cvalues[lease.handle-1]
	m.sh.cvalues[lease.handle-1] = nil
	m.sh.utf8Free = append(m.sh.utf8Free, lease.handle)
	m.sh.store.Unlock()
	m.release(held)
}
