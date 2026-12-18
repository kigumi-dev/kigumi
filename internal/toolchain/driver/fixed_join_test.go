package driver_test

import (
	"testing"
	"time"
)

const fixedJoinProgram = `import test from std/test
fn result(ok: Bool) -> Result[Int, String] {
    if ok { Ok(7) } else { Err("expected failure") }
}
fn verify(ok: Bool) -> Void! {
    match result(ok) {
        Ok(_) -> fail test.failure("unexpected success")
        Err(text) -> test.expectEq(text.contains("expected"), true)?
    }
}
let good = verify(false) is Ok(_)
let bad = verify(true) is Err(_)
print "${good} ${bad}"
`

func TestFixedJoinVM(t *testing.T) {
	if got := runGeneratedVM(t, fixedJoinProgram, 30*time.Second); got != "true true\n" {
		t.Fatalf("stdout: %q", got)
	}
}

func TestFixedJoinNative(t *testing.T) {
	if got := runGeneratedAOT(t, fixedJoinProgram, 10*time.Second); got != "true true\n" {
		t.Fatalf("stdout: %q", got)
	}
}
