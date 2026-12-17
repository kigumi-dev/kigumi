package vm

import "testing"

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
