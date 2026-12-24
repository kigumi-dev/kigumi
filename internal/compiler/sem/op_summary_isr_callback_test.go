package sem_test

import (
	"strings"
	"testing"
)

func TestInterruptHandlerKnownCallbackIsNotDynamic(t *testing.T) {
	t.Parallel()
	res := checkIsr(t, `
fn applyTo(f: fn() -> Void) {
    f()
}

fn nothing() {}

export(interrupt) {
    pub fn tick() {
        applyTo(nothing)
    }
}
`)
	if out := res.Render(); strings.Contains(out, "E1083") {
		t.Fatalf("a callback known at the call site is not a run-time target:\n%s", out)
	}
	res = checkIsr(t, `
fn applyTo(x: Int, f: fn(Int) -> Int) -> Int {
    f(x)
}

fn ident(x: Int) -> Int {
    x
}

export(interrupt) {
    pub fn tick() {
        _ = applyTo(1, ident)
    }
}
`)
	if out := res.Render(); strings.Contains(out, "E1083") {
		t.Fatalf("a known callback must not report a dynamic target:\n%s", out)
	}
	if out := res.Render(); !strings.Contains(out, "whichever function it holds") {
		t.Fatalf("the allocation note must say the call goes through a function value:\n%s", out)
	}
}

func TestInterruptHandlerUnknownCallbackStaysDynamic(t *testing.T) {
	t.Parallel()
	res := checkIsr(t, `
fn applyTo(f: fn() -> Void) {
    f()
}

fn through(g: fn() -> Void) {
    applyTo(g)
}

export(interrupt) {
    pub fn tick(g: fn() -> Void) {
        through(g)
    }
}
`)
	if out := res.Render(); !strings.Contains(out, "E1083") {
		t.Fatalf("a callback the handler cannot name stays dynamic:\n%s", out)
	}
}
