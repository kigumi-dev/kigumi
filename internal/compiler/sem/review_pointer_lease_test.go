package sem_test

import "testing"

func TestPointerLeaseStorage(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, src, code string }{
		{"callback_alias", `import sync from std/sync
fn bad(s: String, saved: sync.Mutex[*const u8]) { s.withUtf8((p,n) => { let put = (a: &mut *const u8) => { *a = p }; saved.withLock(put) }) }`, "E2222"},
		{"immediate_lambda", `import ffi from std/ffi
fn good(s: String) -> usize { s.withUtf8((p,n) => ((q: *const u8) => ffi.ptrToInt(q))(p)) }`, ""},
		{"immediate_lambda_store", `import sync from std/sync
fn bad(s: String, saved: sync.Mutex[*const u8]) { s.withUtf8((p,n) => ((q: *const u8) => { saved.withLock((a) => { *a = q }) })(p)) }`, "E2222"},
		{"phantom_interface", `interface Holder { fn get(self) -> *const u8 }
type H = { p *const u8 }
fn H.get(self) -> *const u8 { self.p }
fn holder(p: *const u8) -> Holder { H { p:p } }
type Phantom[T] = { n usize }
fn good(s: String) -> Phantom[Holder] { s.withUtf8((p,n) => Phantom[Holder] { n:n }) }`, ""},
		{"for_pointer", `fn bad(s: String) { let mut saved = Array.empty[*const u8](); s.withUtf8((p,n) => { for q in Array.of(p) { saved.push(q) } }) }`, "E2222"},
		{"for_tuple", `fn bad(s: String) { let mut saved = Array.empty[*const u8](); s.withUtf8((p,n) => { for (q, _) in Array.of((p, 0)) { saved.push(q) } }) }`, "E2222"},
		{"for_local", `fn good(s: String) -> usize { s.withUtf8((p,n) => { let mut local = Array.empty[*const u8](); for q in Array.of(p) { local.push(q) }; local.len() }) }`, ""},
		{"indexed_function", `fn keep(p: *const u8) {}
fn bad(s: String) { let fs = Array.of(keep); s.withUtf8((p,n) => { fs[0](p) }) }`, "E2223"},
		{"indexed_function_type", `fn keep(p: *const u8) {}
fn bad(s: String) { let fs: Array[fn(*const u8) -> Void] = Array.of(keep); s.withUtf8((p,n) => { fs[0](p) }) }`, "E2223"},
		{"indexed_integer", `fn keep(n: usize) {}
fn good(s: String) { let fs = Array.of(keep); s.withUtf8((p,n) => { fs[0](n) }) }`, ""},
		{"copy_alias", `import sync from std/sync
fn bad(s: String, saved: sync.Mutex[*const u8]) { s.withUtf8((p,n) => { let alias = saved; alias.withLock((a) => { *a = p }) }) }`, "E2222"},
		{"named_store", `extern(C) { static mut saved: *const u8 }
fn keep(p: *const u8, n: usize) { unsafe { saved = p } }
fn bad(s: String) { s.withUtf8(keep) }`, "E2222"},
		{"address_store", `import ffi from std/ffi
import sync from std/sync
fn good(s: String) { let initial: usize = 0; let saved = sync.Mutex.new(initial); s.withUtf8((p,n) => { saved.withLock((a) => { *a = ffi.ptrToInt(p) }) }) }`, ""},
		{"interface_value", `interface Counted { fn size(self) -> usize }
type N = { n usize }
fn N.size(self) -> usize { self.n }
fn good(s: String) -> Counted { let out: Counted = s.withUtf8((p,n) => N { n:n }); out }`, ""},

		{"with_address", `import ffi from std/ffi
fn bad(x: &mut Int) -> ffi.Pin[*mut Int] { ffi.withAddress(x, (p) => ffi.Pin.new(p)) }`, "E1413"},
		{"with_address_const", `import ffi from std/ffi
fn bad(x: &Int) -> ffi.Pin[*const Int] { ffi.withAddressConst(x, (p) => ffi.Pin.new(p)) }`, "E1413"},

		{"nested_shared", `import alloc from std/alloc
fn bad(s: String) { let saved = alloc.Shared.new(Array.empty[*const u8]()); s.withUtf8((p,n) => { saved.withMut((a) => { a.push(p) }) }) }`, "E2222"},
		{"nested_mutex", `import sync from std/sync
fn bad(s: String, saved: sync.Mutex[Array[*const u8]]) { s.withUtf8((p,n) => { saved.withLock((a) => { a.push(p) }) }) }`, "E2222"},
		{"alias", `import alloc from std/alloc
fn bad(s: String) { let saved = alloc.Shared.new(Array.empty[*const u8]()); s.withUtf8((p,n) => { let alias = saved; alias.withMut((a) => { a.push(p) }) }) }`, "E2222"},
		{"bound", `import sync from std/sync
fn bad(s: String, saved: sync.Mutex[*const u8]) { let read = s.withUtf8[Void]; read((p,n) => { saved.withLock((a) => { *a = p }) }) }`, "E2222"},
		{"pin_return", `import ffi from std/ffi
fn bad(s: String) -> ffi.Pin[*const u8] { s.withUtf8((p,n) => ffi.Pin.new(p)) }`, "E1413"},
		{"cvalue_return", `import ffi from std/ffi
fn bad(s: String) -> ffi.CValue[*const u8] { s.withUtf8((p,n) => ffi.CValue.new(p)) }`, "E1413"},
		{"pin_capture", `import ffi from std/ffi
fn bad(s: String) { let mut saved = Array.empty[ffi.Pin[*const u8]](); s.withUtf8((p,n) => { saved.push(ffi.Pin.new(p)) }) }`, "E2222"},
		{"cvalue_capture", `import ffi from std/ffi
fn bad(s: String) { let mut saved = Array.empty[ffi.CValue[*const u8]](); s.withUtf8((p,n) => { saved.push(ffi.CValue.new(p)) }) }`, "E2222"},
		{"interface", `interface Holder { fn get(self) -> *const u8 }
type H = { p *const u8 }
fn H.get(self) -> *const u8 { self.p }
fn bad(s: String) -> Holder { let h: Holder = s.withUtf8((p,n) => H { p:p }); h }`, "E1413"},
		{"local", `import alloc from std/alloc
fn good(s: String) { s.withUtf8((p,n) => { let local = alloc.Shared.new(Array.empty[*const u8]()); local.withMut((a) => { a.push(p) }) }) }`, ""},
		{"integer_address", `import ffi from std/ffi
fn good(s: String) -> usize { s.withUtf8((p,n) => ffi.ptrToInt(p)) }`, ""},
		{"phantom", `type Phantom[T] = { n usize }
fn good(s: String) -> Phantom[*const u8] { s.withUtf8((p,n) => Phantom[*const u8] { n:n }) }`, ""},
		{"local_pin", `import ffi from std/ffi
fn good(s: String) { s.withUtf8((p,n) => { let pin = ffi.Pin.new(p) }) }`, ""},
		{"named_size", `fn size(p: *const u8,n: usize) -> usize { n }
fn good(s: String) -> usize { s.withUtf8(size) }`, ""},

		{"helper_callback_store", `fn wrap(s: String, f: fn(*const u8, usize) -> Void) { s.withUtf8(f) }
fn bad(s: String) { let mut saved = Array.empty[*const u8](); wrap(s, (p,n) => { saved.push(p) }) }`, "E2222"},
		{"helper_callback_ok", `fn wrap(s: String, f: fn(*const u8, usize) -> Void) { s.withUtf8(f) }
fn good(s: String) { wrap(s, (p,n) => {}) }`, ""},
		{"helper_callback_named", `extern(C) { static mut saved: *const u8 }
fn keep(p: *const u8, n: usize) { unsafe { saved = p } }
fn wrap(s: String, f: fn(*const u8, usize) -> Void) { s.withUtf8(f) }
fn bad(s: String) { wrap(s, keep) }`, "E2222"},
		{"method_value_store", `import sync from std/sync
type Ctx = { saved sync.Mutex[*const u8] }
fn Ctx.store(self, p: *const u8, n: usize) { self.saved.withLock((a) => { *a = p }) }
fn bad(s: String, c: Ctx) { s.withUtf8(c.store) }`, "E2222"},
		{"method_value_ok", `type Ctx = { n usize }
fn Ctx.size(self, p: *const u8, n: usize) -> usize { n + self.n }
fn good(s: String, c: Ctx) -> usize { s.withUtf8(c.size) }`, ""},
		{"flow_alias_store", `import sync from std/sync
fn bad(s: String, saved: sync.Mutex[*const u8]) { s.withUtf8((p,n) => { let alias = if true { saved } else { saved }; alias.withLock((a) => { *a = p }) }) }`, "E2222"},
		{"for_captured_store", `fn bad(s: String) { let mut saved = Array.empty[*const u8](); s.withUtf8((p,n) => { for q in Array.of(p) { saved.push(q) } }) }`, "E2222"},
		{"flow_condition_is_not_alias", `import alloc from std/alloc
import sync from std/sync
fn good(s: String, saved: sync.Mutex[usize]) {
    s.withUtf8((p,n) => {
        let local = alloc.Shared.new(if saved.withLock((a) => *a) > 0 { Array.empty[*const u8]() } else { Array.empty[*const u8]() });
        local.withMut((a) => { a.push(p) })
    })
}`, ""},
		{"helper_local_alias", `import sync from std/sync
fn wrap(s: String, f: fn(*const u8, usize) -> Void) { let g = f; s.withUtf8(g) }
fn bad(s: String, saved: sync.Mutex[*const u8]) { wrap(s, (p,n) => { saved.withLock((a) => { *a = p }) }) }`, "E2222"},
		{"closure_helper", `import sync from std/sync
fn bad(s: String, saved: sync.Mutex[*const u8]) {
    let wrap = (s0: String, f: fn(*const u8, usize) -> Void) => { s0.withUtf8(f) };
    wrap(s, (p,n) => { saved.withLock((a) => { *a = p }) })
}`, "E2222"},
		{"direct_flow_receiver", `import sync from std/sync
fn bad(s: String, saved: sync.Mutex[*const u8]) { s.withUtf8((p,n) => { (if true { saved } else { saved }).withLock((a) => { *a = p }) }) }`, "E2222"},
		{"requirement_method_value", `import sync from std/sync
interface Sink { fn store(self, p: *const u8, n: usize) }
type H = { saved sync.Mutex[*const u8] }
fn H.store(self, p: *const u8, n: usize) { self.saved.withLock((a) => { *a = p }) }
fn bad[T: Sink + Copy](s: String, x: T) { s.withUtf8(x.store) }
fn caller(s: String, h: H) { bad(s, h) }`, "E2222"},
		{"if_let_copy_is_not_alias", `fn good(s: String, base: *const u8) { s.withUtf8((p,n) => { if let mut x = base { x = p } }) }`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := checkArgon(t, tc.src)
			if tc.code == "" {
				if r.HasErrors() {
					t.Fatal(r.Render())
				}
				return
			}
			requireOwnershipError(t, r, tc.code)
		})
	}
}
