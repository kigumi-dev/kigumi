package driver_test

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"kigumi/internal/toolchain/driver"
)

// shellRedirectParitySrc is ARG3-8's reproduction: a tee that must report a
// full device, and manually built redirect plans (the shape a caller can push
// with planPush) for an fd above 2 and for a `>&` target with a sign. Both
// engines must reject the same shapes; `2>&1` stays accepted.
const shellRedirectParitySrc = `import shell from std/shell
import coreutil from std/shell/coreutil

fn fdPlan(op: Int, fd: Int, target: String) -> shell.Plan {
    let mut p = shell.planNew()
    p = shell.planPush(p, shell.Item.Word)
    p = shell.planPush(p, shell.Item.Text("true"))
    p = shell.planPush(p, shell.Item.Redirect(op, fd))
    p = shell.planPush(p, shell.Item.Text(target))
    p
}

fn main() {
    let sh = host.shell()
    match $"printf x" |> coreutil.tee("/dev/full") |> shell.capture(sh) {
        Ok(_) -> print "tee=ok"
        Err(_) -> print "tee=err"
    }
    match shell.capture(fdPlan(2, 3, "redirect3.txt"), sh) {
        Ok(_) -> print "fd3=ok"
        Err(_) -> print "fd3=err"
    }
    match shell.capture(fdPlan(5, 2, "+1"), sh) {
        Ok(_) -> print "dup=ok"
        Err(_) -> print "dup=err"
    }
    match shell.capture(fdPlan(5, 2, "1"), sh) {
        Ok(_) -> print "dupe=ok"
        Err(_) -> print "dupe=err"
    }
}
`

const shellRedirectParityWant = "tee=err\nfd3=err\ndup=err\ndupe=ok\n"

// shellEarlyExitSrc is ARG3-3's reproduction: an in-process filter feeding a
// command that exits after one byte. The VM used to block forever because the
// filter's pipe reader was never closed.
const shellEarlyExitSrc = `import shell from std/shell
import coreutil from std/shell/coreutil

fn main() {
    let sh = host.shell()
    let mut p = $"head -c 200000 /dev/zero" |> coreutil.cat
    p = shell.planPush(p, shell.Item.Pipe)
    p = shell.planPush(p, shell.Item.Word)
    p = shell.planPush(p, shell.Item.Text("head"))
    p = shell.planPush(p, shell.Item.Word)
    p = shell.planPush(p, shell.Item.Text("-c"))
    p = shell.planPush(p, shell.Item.Word)
    p = shell.planPush(p, shell.Item.Text("1"))
    match (p |> shell.run(sh)) {
        Ok(r) -> print "statuses=${r.statuses.len()}"
        Err(e) -> print "err=${e.message()}"
    }
}
`

// The pipeline's own output (one NUL from /dev/zero) precedes the print.
const shellEarlyExitWant = "\x00statuses=3\n"

func loadShellParityModule(t *testing.T, src string) *driver.Module {
	t.Helper()
	std, _ := filepath.Abs("../../../std")
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "main"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "main/main.kg"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std, Entry: "main/main.kg"})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// TestShellRedirectAndTeeParity pins the native runner to the VM one: a tee
// whose file write fails must fail the run, and both engines must reject the
// same redirect shapes.
func TestShellRedirectAndTeeParity(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("/dev/full is a Linux device and the test uses native shell")
	}
	if _, err := os.Stat("/dev/full"); err != nil {
		t.Skipf("/dev/full is unavailable: %v", err)
	}
	m := loadShellParityModule(t, shellRedirectParitySrc)

	t.Run("vm", func(t *testing.T) {
		var out, errOut bytes.Buffer
		code, err := driver.RunWith(m, driver.RunOptions{Cwd: t.TempDir()}, &out, &errOut, []string{"main/main.kg"})
		if err != nil || code != 0 {
			t.Fatalf("err %v exit %d\n%s", err, code, errOut.String())
		}
		if got := out.String(); got != shellRedirectParityWant {
			t.Errorf("stdout = %q, want %q", got, shellRedirectParityWant)
		}
	})

	t.Run("build", func(t *testing.T) {
		got := runShellParityNative(t, m)
		if got != shellRedirectParityWant {
			t.Errorf("native stdout = %q, want %q", got, shellRedirectParityWant)
		}
	})
}

// TestShellEarlyExitParity pins ARG3-3 on both engines and fails instead of
// hanging if the filter unblocking regresses.
func TestShellEarlyExitParity(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("uses /dev/zero and POSIX head")
	}
	m := loadShellParityModule(t, shellEarlyExitSrc)

	t.Run("vm", func(t *testing.T) {
		type result struct {
			out    string
			errOut string
			code   int
			err    error
		}
		done := make(chan result, 1)
		go func() {
			var out, errOut bytes.Buffer
			code, err := driver.RunWith(m, driver.RunOptions{Cwd: t.TempDir()}, &out, &errOut, []string{"main/main.kg"})
			done <- result{out.String(), errOut.String(), code, err}
		}()
		select {
		case r := <-done:
			if r.err != nil || r.code != 0 {
				t.Fatalf("err %v exit %d\n%s", r.err, r.code, r.errOut)
			}
			if r.out != shellEarlyExitWant {
				t.Errorf("stdout = %q, want %q", r.out, shellEarlyExitWant)
			}
		case <-time.After(60 * time.Second):
			t.Fatal("VM pipeline deadlocked: the in-process filter never unblocked after the downstream command exited")
		}
	})

	t.Run("build", func(t *testing.T) {
		if got := runShellParityNative(t, m); got != shellEarlyExitWant {
			t.Errorf("native stdout = %q, want %q", got, shellEarlyExitWant)
		}
	})
}

// runShellParityNative builds m, runs it under a deadline and returns stdout.
// A binary that hangs is killed and fails the test rather than stalling the
// suite.
func runShellParityNative(t *testing.T, m *driver.Module) string {
	t.Helper()
	if testCompiler().CCompiler() == nil {
		t.Skip("no C compiler")
	}
	exe := filepath.Join(t.TempDir(), "prog")
	var buildErr bytes.Buffer
	if ok, err := testBuild(m, exe, &buildErr); err != nil || !ok {
		t.Fatalf("build: %v\n%s", err, buildErr.String())
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe)
	cmd.Dir = t.TempDir()
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	if ctx.Err() != nil {
		t.Fatalf("native binary did not finish: %v\nstderr: %s", ctx.Err(), errOut.String())
	}
	if err != nil {
		t.Fatalf("run: %v\nstderr: %s", err, errOut.String())
	}
	return out.String()
}
