package sem_test

import (
	"strings"
	"testing"

	"kigumi/internal/compiler/sem"
	"kigumi/internal/compiler/syntax"
	"kigumi/internal/devkit/semfixture"
	"kigumi/internal/lang/token"
	"kigumi/internal/toolchain/contract/schema"
)

func checkArgon(t *testing.T, src string) *sem.Result {
	t.Helper()
	main := &sem.Package{Path: "main"}
	main.Entry = syntax.Parse(token.NewFile("main/main.kg", []byte(src)))
	if main.Entry.HasErrors() {
		t.Fatalf("parse errors:\n%s", main.Entry.Dump())
	}
	main.Files = []*syntax.Tree{main.Entry}
	return sem.CheckWith(&sem.Module{Packages: append(semfixture.LoadStd(t, "../../../std"), main)}, schema.GenerateDerive)
}

// ARG3-2: parentheses around the callee change no dispatch, so `(saved.push)(p)`
// must trip the lease-store check exactly like `saved.push(p)`.
func TestParenthesizedCalleeKeepsLeaseChecks(t *testing.T) {
	t.Parallel()
	const stored = `import ffi from std/ffi

fn leak() -> *mut i32 {
    let mut x: i32 = 7
    let mut saved = Array.empty[*mut i32]()
    ffi.withAddress(&mut x, (p: *mut i32) => {
        (saved.push)(p)
    })
    saved[0]
}
`
	if out := checkArgon(t, stored).Render(); !strings.Contains(out, "E2222") {
		t.Fatalf("a parenthesized method callee must store-report:\n%s", out)
	}
	const passed = `import ffi from std/ffi

fn stash(p: *mut i32) {
    unsafe { ffi.writeI32(p, 1) }
}

fn leak() {
    let mut x: i32 = 0
    ffi.withAddress(&mut x, (p: *mut i32) => {
        (stash)(p)
    })
}
`
	if out := checkArgon(t, passed).Render(); !strings.Contains(out, "E2223") {
		t.Fatalf("a parenthesized callee must passed-report:\n%s", out)
	}
	const inScope = `import ffi from std/ffi

fn write() {
    let mut x: i32 = 0
    ffi.withAddress(&mut x, (p: *mut i32) => {
        (ffi.writeI32)(p, 9)
    })
}
`
	if out := checkArgon(t, inScope).Render(); strings.Contains(out, "E2222") || strings.Contains(out, "E2223") {
		t.Fatalf("a pointer kept inside the callback must pass:\n%s", out)
	}
}

// ARG2-5: a record holding `&mut` moved into a local keeps reaching the caller's
// storage, so a pure body must not write through it.
func TestPureFnCallerMutationThroughCopiedHolder(t *testing.T) {
	t.Parallel()
	const bad = `type R = { pub mut v Int }
type Holder['a] = { pub mut r &'a mut R }

pure fn poke['a](h: Holder['a]) {
    let mut localH = h
    localH.r.v = 1
}
`
	if out := checkArgon(t, bad).Render(); !strings.Contains(out, "E904") {
		t.Fatalf("a copied holder must report caller mutation:\n%s", out)
	}
	const ok = `type R = { pub mut v Int }
type Holder['a] = { pub mut r &'a mut R }

pure fn pokeOwn() {
    let mut r = R { v: 0 }
    let mut h = Holder { r: &mut r }
    h.r.v = 1
}
`
	if out := checkArgon(t, ok).Render(); strings.Contains(out, "E904") {
		t.Fatalf("a holder over a local must stay pure:\n%s", out)
	}
	const plainCopy = `type R = { pub mut v Int }

pure fn bumpCopy(r0: R) -> Int {
    let mut r = r0
    r.v = r.v + 1
    r.v
}
`
	if out := checkArgon(t, plainCopy).Render(); strings.Contains(out, "E904") {
		t.Fatalf("a by-value record copy stays local:\n%s", out)
	}
}

// ARG2-7 is an audit false positive: a `&mut T` (T a direct aggregate) is a
// pointer to the *boxed* record, so a computed scalar stored through it takes a
// box. E2125 is the sound diagnostic; the same holds for a `mut self` receiver.
func TestLentDirectFieldStoreStillBoxes(t *testing.T) {
	t.Parallel()
	const free = `type Counter = { pub mut hits Int }

noalloc fn bumpFree(w: &mut Counter) {
    w.hits = w.hits + 1
}
`
	if out := checkArgon(t, free).Render(); !strings.Contains(out, "E2125") {
		t.Fatalf("a computed store into a borrowed direct record must report E2125:\n%s", out)
	}
	const self = `type Counter = { pub mut hits Int }

noalloc fn Counter.bump(mut self) {
    self.hits = self.hits + 1
}
`
	if out := checkArgon(t, self).Render(); !strings.Contains(out, "E2125") {
		t.Fatalf("a computed store into a `mut self` direct record must report E2125:\n%s", out)
	}
	const constStore = `type Counter = { pub mut hits Int }

noalloc fn reset(w: &mut Counter) {
    w.hits = 0
}
`
	if out := checkArgon(t, constStore).Render(); strings.Contains(out, "E2125") || strings.Contains(out, "E1610") {
		t.Fatalf("an immortal constant needs no box:\n%s", out)
	}
}
