package driver_test

import (
	"testing"
	"time"
)

const ownershipPreservationSource = `import alloc from std/alloc
import ffi from std/ffi
import sync from std/sync

fn retain[T: Send](value: T) -> usize {
    let cell = sync.Mutex.new(value)
    cell.withLock((x) => 1)
}

fn forwarded[T: Send](value: T) -> usize { retain(value) }

let s = "木組み"
let read = s.withUtf8[usize]
let pinned = read((p,n) => {
    let pin = ffi.Pin.new(p)
    unsafe { ffi.Pin.with[*const u8, usize](pin.ptr(), (q) => if ffi.isNull(*q) { 0 } else { n }) }
})
let copied = s.withUtf8((p,n) => {
    let value = ffi.CValue.new(p)
    if value.get() == p { n } else { 0 }
})
let localCount = s.withUtf8((p,n) => {
    let local = alloc.Shared.new(Array.empty[*const u8]())
    local.withMut((a) => { for q in Array.of(p) { a.push(q) }; a.len() })
})
print "${pinned}\n${copied}\n${localCount}\n${forwarded(42)}\n${forwarded("value")}"
`

func TestOwnershipPreservationVM(t *testing.T) {
	t.Parallel()
	if got := runGeneratedVM(t, ownershipPreservationSource, time.Minute); got != "9\n9\n1\n1\n1\n" {
		t.Fatalf("unexpected output %q", got)
	}
}

func TestOwnershipPreservationAOT(t *testing.T) {
	t.Parallel()
	if got := runGeneratedAOT(t, ownershipPreservationSource, time.Minute); got != "9\n9\n1\n1\n1\n" {
		t.Fatalf("unexpected output %q", got)
	}
}
