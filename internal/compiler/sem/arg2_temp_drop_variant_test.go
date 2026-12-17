package sem_test

import (
	"strings"
	"testing"
)

// TestPureTemporaryDropsReported covers the implicit drop paths that ARG2-4
// found missing: a discarded temporary in a match wildcard, a field read
// from a temporary record, a destructuring let, and a `||` miss payload.
func TestPureTemporaryDropsReported(t *testing.T) {
	t.Parallel()
	const decls = `
type Guard = resource { pub tag String }
fn Guard.drop(move self) { print "IMPURE DROP ${self.tag}" }
type Payload = resource { pub tag String }
fn Payload.drop(move self) { print "IMPURE DROP ${self.tag}" }
type Pair = { pub g Guard, pub n Int }
type V = Boxed(g: Payload, n: Int) | Empty
fn makeGuard() -> Guard { Guard { tag: "made" } }
fn makePair() -> Pair { Pair { g: Guard { tag: "made" }, n: 1 } }
fn makeV() -> V { Boxed(g: Payload { tag: "made" }, n: 1) }
fn makeErr() -> Result[Int, Guard] { fail Guard { tag: "fallback" } }
`
	cases := map[string]string{
		"match-wildcard": `pure fn f() -> Int { match makeGuard() { _ -> 1 } }`,
		"is-wildcard":    `pure fn f() -> Bool { makeGuard() is _ }`,
		"field-read":     `pure fn f() -> Int { (Pair { g: Guard { tag: "field" }, n: 42 }).n }`,
		"field-read-call": `pure fn f() -> Int {
	makePair().n
}`,
		"named-payload": `pure fn f() -> Int {
	match makeV() { Boxed { n } -> n, Empty -> 0 }
}`,
		"custom-drop-destructure": `pure fn f() -> Int {
	match (Guard { tag: "drop" }) { Guard { tag } -> 0 }
}`,
		"let-record": `pure fn f() -> Int {
	let Pair { n } = Pair { g: Guard { tag: "let" }, n: 7 }
	n
}`,
		"let-tuple": `pure fn f() -> Int {
	let (_, n) = (Guard { tag: "tuple" }, 9)
	n
}`,
		"let-else": `pure fn f(p: Pair) -> Int {
	let Pair { n, g } = p else { return 0 }
	n
}`,
		"fallback": `pure fn f() -> Int { makeErr() || 0 }`,
	}
	for name, body := range cases {
		out := checkBlocking(t, "", decls+"\n"+body).Render()
		if !strings.Contains(out, "E906") {
			t.Errorf("%s: expected E906 impure-drop, got:\n%s", name, out)
		}
	}
}

// TestPureTemporaryDropsNegativeControls keeps values a binding or the caller
// takes from being reported as dropped.
func TestPureTemporaryDropsNegativeControls(t *testing.T) {
	t.Parallel()
	const decls = `
type Guard = resource { pub tag String }
fn Guard.drop(move self) { print "IMPURE DROP ${self.tag}" }
type Pair = { pub g Guard, pub n Int }
type C = { pub a Int, pub b Int }
fn makeOpt() -> Int? { Some(3) }
`
	cases := map[string]string{
		"return-construction": `pure fn f() -> Guard { Guard { tag: "ok" } }`,
		"return-let": `pure fn f() -> Guard {
	let g = Guard { tag: "ok" }
	g
}`,
		"bind-both": `pure fn f() -> Guard {
	let Pair { g, n } = Pair { g: Guard { tag: "ok" }, n: 1 }
	_ = n
	g
}`,
		"copy-record-field": `pure fn f() -> Int { (C { a: 1, b: 2 }).a }`,
		"option-miss-unit":  `pure fn f() -> Int { makeOpt() || 3 }`,
		"option-match": `pure fn f() -> Int {
	match Some(3) { Some(n) -> n, None -> 0 }
}`,
	}
	for name, body := range cases {
		out := checkBlocking(t, "", decls+"\n"+body).Render()
		if strings.Contains(out, "E906") {
			t.Errorf("%s: unexpected E906 impure-drop:\n%s", name, out)
		}
	}
}

// TestDuplicateVariantResolvedByScrutinee covers ARG2-9's same-package
// duplicate variant names in both pattern and expression positions.
func TestDuplicateVariantResolvedByScrutinee(t *testing.T) {
	t.Parallel()
	const src = `
type A = Text(String) | Num(Int)
type B = Text(String) | Other
type X = Tag | X1
type Y = Tag | Y1

fn fromA(a: A) -> String {
	match a { Text(s) -> s, Num(n) -> "num" }
}
fn fromB(b: B) -> String {
	match b { Text(s) -> s, Other -> "other" }
}
fn makeA() -> A { Text("a") }
fn makeB() -> B { Text("b") }
fn makeX() -> X { Tag }
fn makeY() -> Y { Tag }
fn annotated() -> B {
	let b: B = Text("b")
	b
}
`
	out := checkBlocking(t, "", src).Render()
	for _, code := range []string{"E129", "E100", "E804"} {
		if strings.Contains(out, code) {
			t.Fatalf("expected duplicate variants to resolve, got %s:\n%s", code, out)
		}
	}
}

// TestDuplicateVariantUnconstrainedStillAmbiguous keeps E129 for a bare
// variant name the scrutinee does not decide.
func TestDuplicateVariantUnconstrainedStillAmbiguous(t *testing.T) {
	t.Parallel()
	const src = `
type A = Text(String) | Num(Int)
type B = Text(String) | Other

fn f(n: Int) -> Int {
	match n { Text(s) -> 1, _ -> 2 }
}
`
	out := checkBlocking(t, "", src).Render()
	if !strings.Contains(out, "E129") {
		t.Fatalf("expected E129 for an unconstrained shared variant, got:\n%s", out)
	}
}

// TestOrPatternNarrowsScrutinee covers ARG2-9's `A | B` narrowing in both
// match arms and `is` conditions.
func TestOrPatternNarrowsScrutinee(t *testing.T) {
	t.Parallel()
	const src = `
type K = A | B | C

fn viaMatch(k: K) -> Int {
	match k {
		A | B -> match k { A -> 1, B -> 2 },
		C -> 3,
	}
}

fn viaIs(k: K) -> Int {
	if k is A | B {
		match k { A -> 1, B -> 2 }
	} else {
		3
	}
}
`
	if out := checkBlocking(t, "", src).Render(); out != "" {
		t.Fatalf("expected no diagnostics, got:\n%s", out)
	}
}

// TestOrPatternNarrowingStaysSound keeps an inner match exhaustive only when
// the union really covers it.
func TestOrPatternNarrowingStaysSound(t *testing.T) {
	t.Parallel()
	missing := `
type K = A | B | C

fn f(k: K) -> Int {
	match k {
		A | B -> match k { A -> 1 },
		C -> 2,
	}
}
`
	if out := checkBlocking(t, "", missing).Render(); !strings.Contains(out, "E814") {
		t.Fatalf("expected E814 for the missing B arm, got:\n%s", out)
	}
	wildcard := `
type K = A | B | C

fn f(k: K) -> Int {
	match k {
		A | _ -> match k { A -> 1 },
		C -> 2,
	}
}
`
	if out := checkBlocking(t, "", wildcard).Render(); !strings.Contains(out, "E814") {
		t.Fatalf("expected E814: a wildcard alternative cannot narrow, got:\n%s", out)
	}
}
