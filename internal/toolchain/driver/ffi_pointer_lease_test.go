package driver_test

import (
	"testing"
	"time"
)

func TestFFIPointerLeaseCopyIsolation(t *testing.T) {
	const src = `import ffi from std/ffi
import mem from std/mem
fn exercise(initial: *mut u8) {
let mut p = initial
let saved = p
ffi.withAddress(&mut p, (cell: *mut *mut u8) => {
    unsafe { mem.volatileWrite(cell, ffi.intToPtr[u8](73)) }
})
print "${ffi.ptrToInt(ffi.toConst(p))} ${ffi.ptrToInt(ffi.toConst(saved))}"
}
exercise(unsafe { ffi.intToPtr[u8](42) })
`
	for _, native := range []bool{false, true} {
		name := "VM"
		if native {
			name = "native"
		}
		t.Run(name, func(t *testing.T) {
			var got string
			if native {
				got = runGeneratedAOT(t, src, time.Minute)
			} else {
				got = runGeneratedVM(t, src, time.Minute)
			}
			if got != "73 42\n" {
				t.Fatalf("got %q", got)
			}
		})
	}
}

func TestStringUTF8PointerHandleRoundTrip(t *testing.T) {
	const src = `import ffi from std/ffi
let s = "hello"
let same = s.withUtf8((p: *const u8, n: usize) => {
    let address = ffi.ptrToInt(p)
    let restored = unsafe { ffi.intToPtr[u8](address) }
    let nested = s.withUtf8((q: *const u8, m: usize) => {
        p == q && address == ffi.ptrToInt(q) && m == n
    })
    address != 0 && p == ffi.toConst(restored) && n == 5 && nested
})
print "${same}"
`
	for _, native := range []bool{false, true} {
		name := "VM"
		if native {
			name = "native"
		}
		t.Run(name, func(t *testing.T) {
			var got string
			if native {
				got = runGeneratedAOT(t, src, time.Minute)
			} else {
				got = runGeneratedVM(t, src, time.Minute)
			}
			if got != "true\n" {
				t.Fatalf("got %q", got)
			}
		})
	}
}
