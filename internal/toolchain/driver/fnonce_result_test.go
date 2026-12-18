package driver_test

import (
	"testing"
	"time"
)

const onceBorrowResult = `import {Shared} from std/alloc
import {Mutex} from std/sync
import ffi from std/ffi
fn value(n: Int) -> Result[Int, Void] { if n == 0 { Err(()) } else { Ok(n) } }
fn shared(cell: &Shared[Int]) -> Result[Int, Void] {
    cell.withMut((v: &mut Int) => {
        let n = value(*v)?
        if n < 0 { fail () }
        Ok(n + 2)
    })
}
fn locked(cell: &Mutex[Int]) -> Result[Int, Void] {
    cell.withLock((v) => { let n = value(*v)?; if n < 0 { fail () }; Ok(n + 2) })
}
fn pinned(p: *mut u8) -> Result[Int, Void] {
    unsafe { ffi.Pin.with(p, (v: &Int) => { let n = value(*v)?; if n < 0 { fail () }; Ok(n + 2) }) }
}
fn render(r: Result[Int, Void]) -> String { match r { Ok(n) -> "${n}", Err(_) -> "err" } }
for n in Array.of(1, 0, -1) {
    let s = Shared.new(n)
    let m = Mutex.new(n)
    let p = ffi.Pin.new(n)
    print "${render(shared(&s))} ${render(locked(&m))} ${render(pinned(p.ptr()))}"
}
`

func TestFnOnceBorrowResult(t *testing.T) {
	const want = "3 3 3\nerr err err\nerr err err\n"
	t.Run("vm", func(t *testing.T) {
		if got := runGeneratedVM(t, onceBorrowResult, time.Minute); got != want {
			t.Fatalf("stdout %q, want %q", got, want)
		}
	})
	t.Run("native", func(t *testing.T) {
		if got := runGeneratedAOT(t, onceBorrowResult, time.Minute); got != want {
			t.Fatalf("stdout %q, want %q", got, want)
		}
	})
}
