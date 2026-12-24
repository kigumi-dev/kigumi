package vm_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"kigumi/internal/backend/vm"
)

const foreignDeadBranchSrc = `extern(C) {
    fn abs(x: i32) -> i32
}

fn pick(run: Bool) -> i32 {
    if run { unsafe { abs(-3) } } else { 7 }
}

fn main() -> Void! {
    print("${pick(%t)}")
    Ok(())
}
`

func TestRunForeignCallFailsOnlyWhenExecuted(t *testing.T) {
	t.Parallel()
	prog := buildRunnableProgram(t, strings.Replace(foreignDeadBranchSrc, "%t", "false", 1))
	if ok, _ := vm.Supports(prog); ok {
		t.Fatal("strict Supports must still name the foreign function")
	}
	if ok, why := vm.SupportsRun(prog); !ok {
		t.Fatalf("Supports refused a program whose foreign call is never reached: %s", why)
	}
	var out, errOut bytes.Buffer
	if code, err := vm.Run(prog, vm.Options{}, &out, &errOut); err != nil || code != 0 || out.String() != "7\n" {
		t.Fatalf("code=%d err=%v out=%q", code, err, out.String())
	}

	prog = buildRunnableProgram(t, strings.Replace(foreignDeadBranchSrc, "%t", "true", 1))
	_, err := vm.Run(prog, vm.Options{}, &out, &errOut)
	var u *vm.Unsupported
	if !errors.As(err, &u) || u.What != "foreign function abs" || u.Site.Line != 6 {
		t.Fatalf("err = %v, want unsupported foreign function abs at line 6", err)
	}
	if !strings.Contains(u.Text(), "foreign function abs is not supported by the VM (called from ") {
		t.Errorf("text = %q", u.Text())
	}
}

const foreignValueSrc = `extern(C) {
    fn abs(x: i32) -> i32
}

fn apply(f: extern(C) fn(i32) -> i32) -> i32 {
    unsafe { f(1) }
}

fn main() -> Void! {
    print("start")
    if %t {
        _ = apply(abs)
    }
    print("ok")
    Ok(())
}
`

func TestRunForeignFnValueFailsOnlyWhenCalled(t *testing.T) {
	t.Parallel()
	prog := buildRunnableProgram(t, strings.Replace(foreignValueSrc, "%t", "false", 1))
	if ok, why := vm.SupportsRun(prog); !ok {
		t.Fatalf("SupportsRun refused an unreached foreign fn value: %s", why)
	}
	var out, errOut bytes.Buffer
	if code, err := vm.Run(prog, vm.Options{}, &out, &errOut); err != nil || code != 0 || out.String() != "start\nok\n" {
		t.Fatalf("code=%d err=%v out=%q", code, err, out.String())
	}

	prog = buildRunnableProgram(t, strings.Replace(foreignValueSrc, "%t", "true", 1))
	_, err := vm.Run(prog, vm.Options{}, &out, &errOut)
	var u *vm.Unsupported
	if !errors.As(err, &u) || u.What != "foreign function abs" || u.Site.File == "" {
		t.Fatalf("err = %v, want a foreign function abs trap with a site", err)
	}
}
