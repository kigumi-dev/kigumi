package driver_test

import (
	"slices"
	"testing"
)

var tickParitySources = map[string]string{
	"fixed_of_boxed": `fn main() {
    let s = "ab"
    eprint "go"
    let xs = [s, "cd", "ef"]
    print "ok ${xs.len()}"
}
`,
	"fixed_fill_boxed": `fn main() {
    let s = "ab"
    eprint "go"
    let xs = [s; 5]
    print "ok ${xs.len()}"
}
`,
	"fixed_generate": `import array from std/array
fn main() {
    eprint "go"
    let xs = array.generate[String, 4]((i: usize) => "g")
    print "ok ${xs.len()}"
}
`,
	"fixed_from_array": `import array from std/array
fn main() {
    let src = Array.of("a", "b", "c")
    eprint "go"
    let xs = array.fromArray[String, 3](&src).unwrap()
    print "ok ${xs.len()}"
}
`,
	"fixed_from_array_move": `import array from std/array
fn main() {
    let src = Array.of("a", "b", "c")
    eprint "go"
    let xs = array.fromArrayMove[String, 3](src).unwrap()
    print "ok ${xs.len()}"
}
`,
	"fixed_bytes_to_bytes": `import array from std/array
fn main() {
    let xs: [u8; 6] = [1, 2, 3, 4, 5, 6]
    eprint "go"
    let b = array.toBytes(xs)
    print "ok ${b.len()}"
}
`,
	"fixed_bytes_round_trip": `import array from std/array
fn main() {
    let xs: [u8; 6] = [1, 2, 3, 4, 5, 6]
    eprint "go"
    let raw = array.toBytes(xs)
    let ys = raw.toFixed[6]().unwrap()
    print "ok ${ys.len()}"
}
`,
	"debug_plain_array": `fn main() {
    let ys = Array.of(1, 2, 3)
    eprint "go"
    let s = debug(&ys)
    print "ok ${s.len()}"
}
`,
	"fixed_cross_array_push": `fn main() {
    let xs = [1, 2, 3, 4]
    let mut all = Array.empty[[Int; 4]]()
    eprint "go"
    all.push(xs)
    print "ok ${all.len()}"
}
`,
	"fixed_cross_record_field": `type Rec = { name String, cells [u8; 4] }
fn main() {
    let s = "ab"
    eprint "go"
    let r = Rec { name: s, cells: [1, 2, 3, 4] }
    print "ok ${r.cells[3]}"
}
`,
	"fixed_copy_boxed": `fn main() {
    let a = ["a", "b", "c"]
    eprint "go"
    let mut b = a
    b[1] = "z"
    print "ok ${a[1]} ${b[1]}"
}
`,
	"fixed_erased_index": `fn at[T: Copy, const N: usize](xs: [T; N], i: usize) -> T? {
    xs.get(i)
}
fn main() {
    let xs = [1, 2, 3, 4]
    eprint "go"
    print "ok ${at(xs, 2) || 0}"
}
`,
	"fixed_display_generic": `fn show[X](x: X) -> Int {
    debug(&x).len().toInt() || 0
}
fn main() {
    let xs: [u8; 6] = [1, 2, 3, 4, 5, 6]
    eprint "go"
    print "ok ${show(xs)}"
}
`,
	"fixed_display_twice": `fn show[X](x: X) -> Int {
    debug(&x).len().toInt() || 0
}
fn main() {
    let xs: [u32; 6] = [1000000, 2, 3, 4, 5, 6]
    eprint "go"
    print "ok ${show(xs)} ${show(xs)}"
}
`,
	"fixed_nested_debug": `type Rec = {
    pub name String
    pub cells [u8; 4]
    pub grid [[u16; 3]; 2]
}
fn main() {
    let r = Rec { name: "n", cells: [9, 8, 7, 6], grid: [[1, 2, 3], [4, 5, 6]] }
    eprint "go"
    print "ok ${debug(&r).len()}"
}
`,
	"fixed_array_push_dbg": `fn main() {
    let a: [u8; 4] = [1, 2, 3, 4]
    let b: [u8; 4] = [5, 6, 7, 8]
    let mut arrs = Array.empty[[u8; 4]]()
    eprint "go"
    arrs.push(a)
    arrs.push(b)
    print "ok ${debug(&arrs).len()}"
}
`,
	"fixed_erased_iter": `fn sum[T, const N: usize](xs: [T; N]) -> Int {
    let mut n = 0
    for _ in xs {
        n = n + 1
    }
    n
}
fn main() {
    let xs: [u16; 9] = [1, 2, 3, 4, 5, 6, 7, 8, 9]
    eprint "go"
    print "ok ${sum(xs)} ${sum(xs)}"
}
`,
	"share_copy_fill": `type Text = { s String }
fn text(s: String) -> Text { Text { s: s } }
fn main() {
    let value = text("hello")
    eprint "go"
    let xs = [value; 1]
    if xs[0].s != "hello" { let none: Int? = None; none.unwrap() }
    print "ok"
}
`,
	"share_copy_duplicate": `type Text = { s String }
fn text(s: String) -> Text { Text { s: s } }
fn duplicate[T: Copy](value: T) -> (T, T) { (value, value) }
fn main() {
    let value = text("hello")
    eprint "go"
    let (left, right) = duplicate(value)
    if left.s != "hello" || right.s != "hello" { let none: Int? = None; none.unwrap() }
    print "ok"
}
`,
	"share_copy_mutable": `type Text = { mut s String }
fn text(s: String) -> Text { Text { s: s } }
fn duplicate[T: Copy](value: T) -> (T, T) { (value, value) }
fn main() {
    let value = text("hello")
    eprint "go"
    let (first, right) = duplicate(value)
    let mut left = first
    left.s = "changed"
    if right.s != "hello" { let none: Int? = None; none.unwrap() }
    print "ok"
}
`,
	"interp": `type E = {}

fn E.tag(self) -> Int {
    1
}

fn mk(n: Int) -> Int {
    let mut c = 0
    for i in 0..n {
        let e = E {}
        c = c + e.tag()
    }
    c
}

fn main() {
    print "${mk(2)}"
}
`,
	"empty_record": `type E = {}

fn E.tag(self) -> Int {
    1
}

fn mk(n: Int) -> Int {
    let mut c = 0
    for i in 0..n {
        let e = E {}
        c = c + e.tag()
    }
    c
}

fn main() {
    let k = mk(2)
    print "ok"
}
`,
	"array_push": `fn main() {
    let mut xs = Array.empty[Int]()
    for i in 0..20 {
        xs.push(i)
    }
    let mut ys = Array.empty[Int]()
    ys.push(1)
    print "ok"
}
`,
	"tryreserve_push": `fn main() {
    let mut xs = Array.empty[Int]()
    xs.tryReserve(8).unwrap()
    for i in 0..12 {
        xs.push(i)
    }
    print "ok"
}
`,
	"trypush_push": `fn main() {
    let mut xs = Array.empty[Int]()
    xs.tryPush(1).unwrap()
    for i in 0..12 {
        xs.push(i)
    }
    print "ok"
}
`,
}

// An `allocator` block's guard and an async Future are runtime headers native
// builds with opaque_in/rt_opaque — one refusable allocation each. Neither op
// has an Err form, so the refusal is fatal on both backends, unlike a try*
// primitive whose refusal is reported. The eprint arms the sweep in both, so
// only the guarded window is counted.
var opaqueHeaderSources = map[string]string{
	"allocator_block_scope": `import {Arena} from std/alloc
fn main() -> Void! {
    let a = Arena.create()?
    eprint "go"
    let n = allocator a.scope() { Bytes.tryZeros(16).unwrap().len() }
    print "ok ${n}"
}
`,
	"async_future_run": `import task from std/task
async fn f() -> Result[Int, AllocError] {
    let b = Bytes.tryZeros(4)?
    Ok(b.len().toInt() || 0)
}
fn main() {
    eprint "go"
    let ex = task.currentThreadExecutor()
    match ex.runToCompletion(f()) { Ok(n) -> print "ok ${n}", Err(_) -> print "err" }
}
`,
}

// Zero-field records, interpolated strings and Array growth take the same refusable allocations on both backends.
func TestTickParityAgrees(t *testing.T) {
	t.Parallel()
	for name, src := range tickParitySources {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := loadSweepModule(t, src, "")
			vmExits := vmSweepExits(t, m)
			if vmExits[0] == 0 {
				t.Fatalf("vm: the first allocation was not refused: %v", vmExits)
			}
			if native := nativeSweepExits(t, m); !slices.Equal(vmExits, native) {
				t.Errorf("fault sweep exits differ\nvm:     %v\nnative: %v", vmExits, native)
			}
		})
	}
}

// Both headers are fatal when refused, so the sweep stays outside every try: the VM must refuse at the same N as native.
func TestOpaqueHeaderTicksAgree(t *testing.T) {
	t.Parallel()
	for name, src := range opaqueHeaderSources {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := loadSweepModule(t, src, "")
			vmExits := vmSweepExitsTo(t, m, bindSweep, true)
			if vmExits[0] == 0 {
				t.Fatalf("vm: the first allocation after eprint was not refused: %v", vmExits)
			}
			if native := nativeSweepExitsTo(t, m, bindSweep, true); !slices.Equal(vmExits, native) {
				t.Errorf("fault sweep exits differ\nvm:     %v\nnative: %v", vmExits, native)
			}
		})
	}
}

// The programs these fixtures accept must survive a refusal at every allocation on both backends;
// recoverable_bound_pure_impl is accepted only when the impl that runs is judged, not its declaration.
func TestRecoverableBoundInstanceSurvivesSweep(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"recoverable_bound_instance_ok", "recoverable_bound_pure_impl"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := loadSweepModule(t, fixtureSource(t, name), "recoverable-only")
			for backend, exits := range map[string][]int{"vm": vmSweepExits(t, m), "native": nativeSweepExits(t, m)} {
				for i, code := range exits {
					if code != 0 {
						t.Errorf("%s N=%d: exit %d", backend, i+1, code)
					}
				}
			}
		})
	}
}
