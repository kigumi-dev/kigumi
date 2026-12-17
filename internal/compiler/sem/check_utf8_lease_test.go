package sem_test

import (
	"strings"
	"testing"
)

func TestStringUTF8Lease(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, src, code string }{
		{"length", `fn size(s: String) -> usize { s.withUtf8((p, n) => n) }`, ""},
		{"return", `fn bad(s: String) -> *const u8 { s.withUtf8((p, n) => p) }`, "E1413"},
		{"record", `type R = { p *const u8 }
fn bad(s: String) -> R { s.withUtf8((p, n) => R { p: p }) }`, "E1413"},
		{"closure", `fn bad(s: String) -> fn() -> *const u8 { s.withUtf8((p, n) => () => p) }`, "E1413"},
		{"bound", `fn bad(s: String) -> *const u8 {
    let f = s.withUtf8[*const u8]
    f((p, n) => p)
}`, "E1413"},
		{"generic", `fn bad[R](s: String, f: fn(*const u8, usize) -> R) -> R { s.withUtf8(f) }`, "E1413"},
		{"capture", `fn bad(s: String) {
    let mut saved = Array.empty[*const u8]()
    s.withUtf8((p, n) => { saved.push(p) })
}`, "E2222"},
		{"bound_capture", `fn bad(s: String) {
    let mut saved = Array.empty[*const u8]()
    let read = s.withUtf8[Void]
    read((p, n) => { saved.push(p) })
}`, "E413"},
		{"helper", `fn keep(p: *const u8) {}
fn bad(s: String) { s.withUtf8((p, n) => keep(p)) }`, "E2223"},
		{"foreign", `extern(C) { fn consume(p: *const u8, n: usize) -> usize }
fn good(s: String) -> usize { s.withUtf8((p, n) => unsafe { consume(p, n) }) }`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := checkArgon(t, tc.src)
			if tc.code == "" {
				if r.HasErrors() {
					t.Fatal(r.Render())
				}
			} else if !strings.Contains(r.Render(), "error["+tc.code+"]") {
				t.Fatalf("want %s:\n%s", tc.code, r.Render())
			}
		})
	}
}
