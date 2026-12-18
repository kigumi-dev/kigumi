package driver_test

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"kigumi/internal/backend/vm"
	"kigumi/internal/toolchain/driver"
)

const sharedReplaceProgram = `import {Shared} from std/alloc
import {Mutex} from std/sync
import task from std/task

type Item = resource { id Int }
fn Item.drop(move self) { print "drop ${self.id}" }

fn shared() {
    let cell = Shared.new(Item { id: 1 })
    let alias = cell.clone()
    let old = cell.replace(Item { id: 2 })
    print "old=${old.id}"
    print "new=${alias.with((x: &Item) => x.id)}"
}

fn exchange(cell: Mutex[Int], start: Int) -> Int {
    let mut total = 0
    for i in start..(start + 100) { total += cell.replace(i) }
    total
}

async fn concurrent() -> Int! {
    let cell = Mutex.new(0)
    let pool = task.BlockingPool.new(2)
    let a = pool.run(() => exchange(cell, 1))?
    let b = pool.run(() => exchange(cell, 101))?
    let first = await a
    let second = await b
    first + second + cell.replace(0)
}

shared()
let cell = Mutex.new(Array.of(1, 2))
let alias = cell
let mut old = cell.replace(Array.of(3))
old.push(4)
print "old length=${old.len()}"
print "new length=${alias.withLock((xs: &mut Array[Int]) => xs.len())}"
let words = Shared.new("before")
print words.replace("after")
print words.get()
print "sum=${task.threadPoolExecutor(2).runToCompletion(concurrent())?}"
`

func TestSharedReplace(t *testing.T) {
	want := "old=1\nnew=2\ndrop 1\ndrop 2\nold length=3\nnew length=1\nbefore\nafter\nsum=20100\n"
	t.Run("vm", func(t *testing.T) {
		if got := runGeneratedVM(t, sharedReplaceProgram, 30*time.Second); got != want {
			t.Fatalf("stdout %q, want %q", got, want)
		}
	})
	t.Run("native", func(t *testing.T) {
		if got := runGeneratedAOT(t, sharedReplaceProgram, 30*time.Second); got != want {
			t.Fatalf("stdout %q, want %q", got, want)
		}
	})
}

func TestSharedReplaceBorrowed(t *testing.T) {
	for _, tc := range []struct{ name, source, message string }{
		{"shared_read", `let c = Shared.new(1)
let alias = c.clone()
c.with((x: &Int) => alias.replace(2))`, "Shared is already borrowed"},
		{"shared_write", `let c = Shared.new(1)
let alias = c.clone()
c.withMut((x: &mut Int) => alias.replace(2))`, "Shared is already borrowed"},
		{"mutex", `let c = Mutex.new(1)
c.withLock((x: &mut Int) => c.replace(2))`, "sync.Mutex is not reentrant"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "import {Shared} from std/alloc\nimport {Mutex} from std/sync\n" + tc.source + "\n"
			m := generatedModule(t, src)
			var out, errOut bytes.Buffer
			code, err := driver.RunWith(m, driver.RunOptions{Cwd: t.TempDir()}, &out, &errOut, []string{"main/main.kg"})
			if err != nil || code != 2 || !strings.Contains(errOut.String(), tc.message) {
				t.Fatalf("vm exit %d err %v stderr %q", code, err, errOut.String())
			}
			exe := buildFaultInjectable(t, src)
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, exe)
			cmd.Dir = t.TempDir()
			errOut.Reset()
			cmd.Stderr = &errOut
			if code := exitCodeOf(cmd.Run()); code != 2 || !strings.Contains(errOut.String(), tc.message) {
				t.Fatalf("native exit %d stderr %q", code, errOut.String())
			}
		})
	}
}

func TestSharedReplaceWithoutAllocation(t *testing.T) {
	src := `import {Shared} from std/alloc
import {Mutex} from std/sync
let shared = Shared.new("before")
let mutex = Mutex.new("before")
eprint "go"
let _ = shared.replace("after")
let _ = mutex.replace("after")
`
	a, err := driver.Analyze(generatedModule(t, src))
	if err != nil || a.Res.HasErrors() {
		t.Fatalf("analyze: %v\n%s", err, a.Res.Render())
	}
	var out, errOut bytes.Buffer
	code, err := vm.Run(a.Prog, vm.Options{FaultInjectAt: 1, FaultArmOnEprint: true}, &out, &errOut)
	if err != nil || code != 0 || errOut.String() != "go\n" {
		t.Fatalf("vm exit %d err %v stderr %q", code, err, errOut.String())
	}
	exe := buildFaultInjectable(t, src)
	cmd := exec.Command(exe)
	cmd.Dir = t.TempDir()
	cmd.Env = append(os.Environ(), "KIGUMI_FAIL_ALLOC_ARM=1", "KIGUMI_FAIL_ALLOC_AT=1")
	errOut.Reset()
	cmd.Stderr = &errOut
	if err := cmd.Run(); err != nil || errOut.String() != "go\n" {
		t.Fatalf("native: %v stderr %q", err, errOut.String())
	}
}
