package sem_test

import "testing"

func TestCapturedLeaseContainers(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, binding string
		local         bool
	}{
		{"option", "let alias = Some(saved).unwrap()", false},
		{"array", "let alias = Array.of(saved)[0]", false},
		{"option_local_binding", "let wrapped = Some(saved); let alias = wrapped.unwrap()", false},
		{"array_local_binding", "let wrapped = Array.of(saved); let alias = wrapped[0]", false},
		{"local_option", "let alias = Some(saved).unwrap()", true},
		{"local_array", "let alias = Array.of(saved)[0]", true},
		{"fresh_call", "let alias = fresh(saved)", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			outer, inner := "", ""
			init := "let saved = sync.Mutex.new(Slot { p: ffi.null[u8]() })\n"
			if tc.local && tc.name != "fresh_call" {
				inner = init
			} else {
				outer = init
			}
			src := `import sync from std/sync
import ffi from std/ffi
@unsafeGuarantee(Send)
type Slot = resource { pub mut p *const u8 }
fn fresh(previous: sync.Mutex[Slot]) -> sync.Mutex[Slot] {
    sync.Mutex.new(Slot { p: ffi.null[u8]() })
}
fn use(s: String) {
` + outer + `    s.withUtf8((p: *const u8, n: usize) => {
` + inner + tc.binding + `
        alias.withLock((x: &mut Slot) => { x.p = p })
    })
}`
			r := checkArgon(t, src)
			if tc.local {
				if r.HasErrors() {
					t.Fatal(r.Render())
				}
				return
			}
			requireOwnershipError(t, r, "E2222")
		})
	}
}
