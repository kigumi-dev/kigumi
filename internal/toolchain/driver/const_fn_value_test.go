package driver_test

import (
	"testing"
	"time"
)

const constFnValues = `import array from std/array
fn size[const N: usize]() -> usize { N }
fn choose[const YES: Bool](a: Int, b: Int) -> Int { if YES { a } else { b } }
fn identity[T: Copy, const N: usize](value: T) -> T { print "${N}"; value }
fn forwarded[const N: usize]() -> fn() -> usize { size[N] }
fn within[const N: usize]() -> fn() -> usize { () => { let f = size[N]; f() } }
let a: fn() -> usize = size[3]
let b: fn() -> usize = size[5]
print "${a()} ${b()} ${a()}"
let yes = choose[true]
let no = choose[false]
print "${yes(4, 9)} ${no(4, 9)}"
print "${forwarded[7]()()}"
print "${within[8]()()}"
let id: fn(Int) -> Int = identity[Int, 10]
print "${id(11)}"
let filled: fn(Int) -> [Int; 3] = array.filled[Int, 3]
let inferred: fn(Int) -> [Int; 2] = array.filled
print "inferred=${inferred(5)[1]}"
let xs = filled(6)
let len: fn() -> usize = xs.len
print "${len()} ${xs[2]}"
`

const constMethodValues = `type Sized[const N: usize] = { value Int }
fn Sized[N].size(self) -> usize { N }
fn Sized[N].add[const M: usize](self) -> usize { N + M }
fn Sized[N].valueWith[T: Eq, const M: usize](self, value: T) -> Bool { print "${N} ${M}"; value == value }
type Owned[const N: usize] = resource { value Int }
fn Owned[N].drop(move self) { print "drop ${self.value}" }
fn Owned[N].consume[const M: usize](self) -> usize { N + M }
fn forward[const N: usize](s: Sized[N]) -> fn() -> usize { s.size }
let s = Sized[4] { value: 1 }
let size: fn() -> usize = s.size
let add: fn() -> usize = s.add[2]
let equal: fn(Int) -> Bool = s.valueWith[Int, 3]
print "${size()} ${add()} ${forward(s)()}"
print "${equal(8)}"
let owned = Owned[5] { value: 9 }
let take = owned.consume[6]
print "${take()} ${take()}"
`

const constAsyncValues = `import task from std/task
async fn later[const N: usize]() -> usize { await task.yieldNow(); N }
fn forward[const N: usize]() -> fn() -> Future[usize] { later[N] }
type Count[const N: usize] = { value Int }
async fn Count[N].add[const M: usize](self) -> usize { await task.yieldNow(); N + M }
fn big[const N: u128]() -> u128 { N }
fn negative[const N: i128]() -> i128 { N }
async fn run() {
    let first: fn() -> Future[usize] = later[3]
    let second = forward[5]()
    let count = Count[7] { value: 1 }
    let method: fn() -> Future[usize] = count.add[11]
    print "${await first()} ${await second()} ${await method()}"
}
let large = big[340282366920938463463374607431768211455]
let small = negative[-170141183460469231731687303715884105728]
print "${large()} ${small()}"
task.currentThreadExecutor().runToCompletion(run())
`

func TestConstGenericFunctionValues(t *testing.T) {
	for _, tc := range []struct{ name, src, want string }{
		{"functions", constFnValues, "3 5 3\n4 9\n7\n8\n10\n11\ninferred=5\n3 6\n"},
		{"methods", constMethodValues, "4 6 4\n4 3\ntrue\n11 11\ndrop 9\n"},
		{"async-wide", constAsyncValues, "340282366920938463463374607431768211455 -170141183460469231731687303715884105728\n3 5 18\n"},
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
