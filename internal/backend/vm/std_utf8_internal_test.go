package vm

import (
	"sync"
	"testing"
)

func TestUTF8LeasesShareIdentityUntilLastRelease(t *testing.T) {
	m := &Machine{sh: newShared()}
	w := m.lane()
	v, other := mkStr([]byte("hello")), mkStr([]byte("hello"))
	defer m.release(v)
	defer m.release(other)
	handle := m.borrowUTF8(v)
	if nested := w.borrowUTF8(v); nested != handle {
		t.Fatalf("nested handle %d differs from %d", nested, handle)
	}
	if distinct := m.borrowUTF8(other); distinct == handle {
		t.Fatal("different strings shared a pointer handle")
	}
	w.releaseUTF8(v)
	if m.cvalue(handle) != v || v.rc != 2 {
		t.Fatal("inner callback released the outer callback's string")
	}
	m.releaseUTF8(v)
	m.releaseUTF8(other)
	if m.cvalue(handle) != nil || len(m.sh.utf8Leases) != 0 || v.rc != 1 || other.rc != 1 {
		t.Fatal("completed callbacks kept string leases alive")
	}
}

func TestUTF8LeasePanicReleasesOnlyItsBorrow(t *testing.T) {
	m := &Machine{sh: newShared()}
	v := mkStr([]byte("hello"))
	defer m.release(v)
	handle := m.borrowUTF8(v)
	func() {
		defer func() { _ = recover() }()
		m.borrowUTF8(v)
		defer m.releaseUTF8(v)
		panic("callback failed")
	}()
	if m.cvalue(handle) != v {
		t.Fatal("failed inner callback invalidated the outer lease")
	}
	m.releaseUTF8(v)
	if m.cvalue(handle) != nil || len(m.sh.utf8Leases) != 0 || v.rc != 1 {
		t.Fatal("completed outer callback kept the failed lease alive")
	}
}

func TestUTF8LeasesReuseOnlyReleasedStringSlots(t *testing.T) {
	m := &Machine{sh: newShared()}
	w := m.lane()
	foreign := m.addCValue(mkStr([]byte("CValue")))
	defer func() { m.release(m.takeCValue(foreign)) }()
	released := m.addCValue(mkStr([]byte("released CValue")))
	m.release(m.takeCValue(released))
	values := []*obj{mkStr([]byte("first")), mkStr([]byte("second")), mkStr([]byte("third"))}
	for _, v := range values {
		defer m.release(v)
	}
	for round := range 128 {
		handles := [3]int64{}
		for i, v := range values {
			handles[i] = m.borrowUTF8(v)
			if handles[i] == foreign || handles[i] == released || m.cvalue(handles[i]) != v {
				t.Fatal("UTF-8 lease reused a CValue slot or a live string slot")
			}
		}
		if nested := w.borrowUTF8(values[0]); nested != handles[0] {
			t.Fatal("nested lease changed identity")
		}
		m.releaseUTF8(values[0])
		if m.cvalue(handles[0]) != values[0] {
			t.Fatal("slot was freed before its last lease ended")
		}
		w.releaseUTF8(values[0])
		m.releaseUTF8(values[1])
		m.releaseUTF8(values[2])
		if len(m.sh.cvalues) != 2+len(values) {
			t.Fatalf("round %d: %d slots, want 2 CValues and 3 simultaneous strings", round, len(m.sh.cvalues))
		}
		for i, v := range values {
			if m.cvalue(handles[i]) != nil || v.rc != 1 {
				t.Fatal("released slot still owns its string")
			}
		}
	}
	if len(m.sh.utf8Leases) != 0 || string(m.cvalue(foreign).str()) != "CValue" || m.cvalue(released) != nil {
		t.Fatal("UTF-8 leases changed general CValue storage")
	}
}

func TestUTF8LeasesAcrossLanes(t *testing.T) {
	m := &Machine{sh: newShared()}
	common := mkStr([]byte("shared"))
	defer m.release(common)
	const workers = 4
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			lane := m.lane()
			local := mkStr([]byte("lane"))
			defer lane.release(local)
			for range 64 {
				shared := lane.borrowUTF8(common)
				own := lane.borrowUTF8(local)
				if shared == own || lane.cvalue(shared) != common || lane.cvalue(own) != local {
					t.Error("concurrent leases changed the pointed-to value")
				}
				lane.releaseUTF8(local)
				lane.releaseUTF8(common)
			}
		}()
	}
	wg.Wait()
	if len(m.sh.cvalues) > workers+1 || len(m.sh.utf8Leases) != 0 || common.rc != 1 {
		t.Fatalf("concurrent leases left %d slots, %d leases and %d string references", len(m.sh.cvalues), len(m.sh.utf8Leases), common.rc)
	}
	for _, v := range m.sh.cvalues {
		if v != nil {
			t.Fatal("completed lanes left an occupied string slot")
		}
	}
}
