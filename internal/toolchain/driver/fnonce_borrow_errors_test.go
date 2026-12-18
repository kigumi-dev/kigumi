package driver_test

import (
	"bytes"
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"

	"kigumi/internal/toolchain/driver"
)

func TestFnOnceBorrowRejectsReuseAndEscape(t *testing.T) {
	for _, tc := range []struct{ name, src, code string }{
		{"moved_capture", `let c = Mutex.new(Array.of(1))
let value = Array.of(2)
c.withLock(move (x) => { *x = value })
print "${value.len()}"`, "E2197"},
		{"callback_twice", `let c = Shared.new(Array.of(1))
let value = Array.of(2)
let f = move (x: &mut Array[Int]) => { *x = value }
c.withMut(f)
c.withMut(f)`, "E2197"},
		{"borrowed_capture", `let c = Mutex.new(Array.of(1))
let value = Array.of(2)
c.withLock((x) => { *x = value })`, "move-from-borrow"},
		{"shared_escape", `async fn read(x: &Int) -> Int { *x }
let c = Shared.new(1)
let future = c.with((x) => read(x))
let saved = Shared.new(future)`, "E2331"},
		{"mutex_escape", `async fn read(x: &mut Int) -> Int { *x }
let c = Mutex.new(1)
let future = c.withLock((x) => read(x))
let saved = Shared.new(future)`, "E2331"},
		{"shared_mut_escape", `async fn read(x: &mut Int) -> Int { *x }
let c = Shared.new(1)
let future = c.withMut((x) => read(x))
let saved = Shared.new(future)`, "E2331"},
		{"pin_escape", `async fn read(x: &Int) -> Int { *x }
let c = ffi.Pin.new(1)
let future = unsafe { ffi.Pin.with(c.ptr(), (x: &Int) => read(x)) }
let saved = Shared.new(future)`, "E2331"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "import {Shared} from std/alloc\nimport {Mutex} from std/sync\nimport ffi from std/ffi\n" + tc.src + "\n"
			res, err := driver.Check(generatedModule(t, src))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(res.Render(), "error["+tc.code+"]") {
				t.Fatalf("want %s:\n%s", tc.code, res.Render())
			}
		})
	}
}

func TestFnOnceBorrowReentry(t *testing.T) {
	for _, tc := range []struct{ name, src, message string }{
		{"mutex", `let c = Mutex.new(1)
let value = Array.of(2)
c.withLock(move (x) => { let owned = value; c.withLock((y) => *y) })`, "sync.Mutex is not reentrant"},
		{"shared_mut", `let c = Shared.new(1)
let alias = c.clone()
c.withMut(move (x) => { let owned = alias; owned.with((y) => *y) })`, "Shared is exclusively borrowed"},
		{"shared_read", `let c = Shared.new(1)
let alias = c.clone()
c.with(move (x) => { let owned = alias; owned.withMut((y) => { *y = 2 }) })`, "Shared is already borrowed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "import {Shared} from std/alloc\nimport {Mutex} from std/sync\n" + tc.src + "\n"
			t.Run("vm", func(t *testing.T) {
				var out, errOut bytes.Buffer
				code, err := driver.RunWith(generatedModule(t, src), driver.RunOptions{Cwd: t.TempDir()}, &out, &errOut, []string{"main/main.kg"})
				if err != nil || code != 2 || !strings.Contains(errOut.String(), tc.message) {
					t.Fatalf("vm exit %d err %v stderr %q", code, err, errOut.String())
				}
			})
			t.Run("native", func(t *testing.T) {
				exe := buildFaultInjectable(t, src)
				ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
				defer cancel()
				cmd := exec.CommandContext(ctx, exe)
				cmd.Dir = t.TempDir()
				out, err := cmd.CombinedOutput()
				if code := exitCodeOf(err); code != 2 || !strings.Contains(string(out), tc.message) {
					t.Fatalf("native exit %d output %q", code, out)
				}
			})
		})
	}
}
