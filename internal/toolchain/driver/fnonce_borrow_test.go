package driver_test

import (
	"testing"
	"time"
)

const onceBorrowValues = `import {Shared} from std/alloc
import {Mutex} from std/sync
import ffi from std/ffi

type Item = resource { id Int }
fn Item.drop(move self) { print "drop ${self.id}" }
fn size(xs: &mut Array[Int]) -> usize { xs.len() }
fn read(x: &Int) -> Int { *x }
fn forward[F: FnOnce[fn(&mut Array[Int]) -> usize]](m: Mutex[Array[Int]], f: F) -> usize {
    m.withLock(f)
}

let words = Mutex.new("before")
let word = "after"
words.withLock(move (x) => { *x = word })
print words.withLock[String]((x) => *x)
let numbers = Mutex.new(Array.of(1))
let values = Array.of(2, 3)
let replace = move (x: &mut Array[Int]) => { *x = values; x.len() }
print "${forward(numbers, replace)} ${numbers.withLock(size)}"
let shared = Shared.new(Array.of(1))
let sharedValues = Array.of(4, 5, 6)
shared.withMut(move (x) => { *x = sharedValues })
print "${shared.with[usize]((x) => x.len())}"
let owned = Item { id: 7 }
let taken = shared.with(move (x) => { print "len=${x.len()}"; owned })
print "taken=${taken.id}"
let held = Shared.new(Item { id: 8 })
let replacement = Item { id: 9 }
held.withMut(move (x) => { *x = replacement })
print "stored=${held.with((x) => x.id)}"
let captured = Item { id: 11 }
held.with(move (x) => { print "capture=${captured.id}" })
print "callback ended"
let pin = ffi.Pin.new(4)
let pinnedItem = Item { id: 10 }
let result = unsafe { ffi.Pin.with[Int, Item](pin.ptr(), move (x) => { print "pin=${x}"; pinnedItem }) }
print "result=${result.id}"
print "plain=${unsafe { ffi.Pin.with(pin.ptr(), read) }}"
`

const onceBorrowFuture = `import {Shared} from std/alloc
import ffi from std/ffi
import task from std/task

async fn work(values: Array[Int]) {
    await task.yieldNow()
    print "future=${values.len()}"
}
fn enqueue(p: *mut u8, future: Future[Void]) {
    unsafe {
        ffi.Pin.with(p, move (s: &Shared[task.Driver]) => {
            s.withMut(move (d) => { d.spawn(future) })
        })
    }
}
fn poll(p: *mut u8) -> String {
    unsafe {
        ffi.Pin.with(p, (s: &Shared[task.Driver]) => s.with((d) => {
            match d.poll() {
                task.Poll.Ready -> "ready"
                task.Poll.Stalled(_) -> "stalled"
                task.Poll.Done -> "done"
            }
        }))
    }
}
let pin = ffi.Pin.new(Shared.new(task.currentThreadExecutor().driver(() => {})))
enqueue(pin.ptr(), work(Array.of(1, 2, 3)))
print poll(pin.ptr())
print poll(pin.ptr())
`

const onceBorrowPlain = `import {Shared} from std/alloc
import {Mutex} from std/sync
import ffi from std/ffi
fn read(x: &Int) -> Int { *x }
fn increment(x: &mut Int) -> Int { *x += 1; *x }
fn locked(m: Mutex[Int], f: fn(&mut Int) -> Int) -> Int { m.withLock(f) }
let m = Mutex.new(1)
let update: fn(&mut Int) -> Int = increment
print "${locked(m, update)} ${m.withLock(update)}"
let bound: fn(fn(&mut Int) -> Int) -> Int = m.withLock[Int]
print "${bound(update)}"
let shared = Shared.new(5)
print "${shared.with(read)} ${shared.withMut(update)}"
let pin = ffi.Pin.new(7)
print "${unsafe { ffi.Pin.with[Int, Int](pin.ptr(), read) }}"
let mut count = 0
m.withLock((x) => { count += 1 })
print "calls=${count}"
`

func TestFnOnceBorrowCallbacks(t *testing.T) {
	for _, tc := range []struct{ name, src, want string }{
		{"values", onceBorrowValues, "after\n2 2\n3\nlen=3\ntaken=7\ndrop 8\nstored=9\ncapture=11\ndrop 11\ncallback ended\npin=4\nresult=10\nplain=4\ndrop 10\ndrop 9\ndrop 7\n"},
		{"future", onceBorrowFuture, "ready\nfuture=3\ndone\n"},
		{"plain", onceBorrowPlain, "2 3\n4\n5 6\n7\ncalls=1\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Run("vm", func(t *testing.T) {
				if got := runGeneratedVM(t, tc.src, time.Minute); got != tc.want {
					t.Fatalf("stdout %q, want %q", got, tc.want)
				}
			})
			t.Run("native", func(t *testing.T) {
				if got := runGeneratedAOT(t, tc.src, time.Minute); got != tc.want {
					t.Fatalf("stdout %q, want %q", got, tc.want)
				}
			})
		})
	}
}
