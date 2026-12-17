package sem_test

import (
	"strings"
	"testing"
)

func TestBlockingTerminalPrimitivesRejected(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"remove":     "async fn run(files: fs.Files, path: Path) -> Void! { files.remove(path) }",
		"removeDir":  "async fn run(files: fs.Files, path: Path) -> Void! { files.removeDir(path) }",
		"rename":     "async fn run(files: fs.Files, path: Path) -> Void! { files.rename(path, path) }",
		"stat":       "async fn run(files: fs.Files, path: Path) -> Void! { _ = files.stat(path)? }",
		"chmod":      "async fn run(files: fs.Files, path: Path) -> Void! { files.chmod(path, 0o600) }",
		"createWith": "async fn run(files: fs.Files, path: Path) -> Void! { _ = files.createWithMode(path, 0o600)? }",
		"sleep":      "async fn run() { time.sleep(time.Duration.millis(1)) }",
	}
	for name, body := range cases {
		src := "import fs from std/fs\nimport {Path} from std/path\nimport time from std/time\n" + body
		out := checkBlocking(t, "single-thread-event-loop", src).Render()
		if !strings.Contains(out, "E1320") {
			t.Errorf("%s: expected E1320, got:\n%s", name, out)
		}
	}
	if out := checkBlocking(t, "single-thread-event-loop", "import time from std/time\nasync fn run() -> i64 { time.now().elapsed().asMillis() }").Render(); out != "" {
		t.Errorf("clock read should stay quiet, got:\n%s", out)
	}
}

func TestCallbackCalleeReachesOperationSummary(t *testing.T) {
	t.Parallel()
	const callers = `
fn invoke(f: fn() -> Bool) -> Bool { f() }
fn identity(f: escaping fn() -> Bool) -> fn() -> Bool { f }
type Holder = { call fn() -> Bool }
fn Holder.invoke(self) -> Bool { (self.call)() }
fn make(f: escaping fn() -> Bool) -> Holder { Holder { call: f } }
fn makeResult(f: escaping fn() -> Bool) -> Holder! { Holder { call: f } }
`
	bodies := map[string]string{
		"direct":        "blocking()",
		"paren":         "(blocking)()",
		"field":         "let holder = Holder { call: blocking }\n holder.call()",
		"fieldParen":    "let holder = Holder { call: blocking }\n (holder.call)()",
		"fieldLocal":    "let holder = Holder { call: blocking }\n let call = holder.call\n call()",
		"argument":      "invoke(blocking)",
		"returned":      "let call = identity(blocking)\n call()",
		"receiver":      "let holder = Holder { call: blocking }\n holder.invoke()",
		"factory":       "let holder = make(blocking)\n (holder.call)()",
		"factoryResult": "let holder = makeResult(blocking)?\n (holder.call)()",
	}
	for name, body := range bodies {
		src := "import fs from std/fs\nimport {Path} from std/path\nlet marker = 0\nfn blocking() -> Bool { host.files().exists(Path.fromString(\"/tmp\").unwrap()) }\n" + callers + "\nasync fn run() -> Bool! {\n" + body + "\n}"
		out := checkBlocking(t, "single-thread-event-loop", src).Render()
		if !strings.Contains(out, "E1320") {
			t.Errorf("%s: expected E1320, got:\n%s", name, out)
		}
	}
}

func TestDropSummaryTracksDestructorFixpoint(t *testing.T) {
	t.Parallel()
	for _, layout := range []string{
		"type Guard = resource { files fs.Files }\nfn Guard.drop(move self) { _ = self.files.exists(Path.fromString(\"/tmp\").unwrap()) }",
		"fn helper() -> Bool { host.files().exists(Path.fromString(\"/tmp\").unwrap()) }\nfn early() -> Bool { helper() }\ntype Guard = resource { files fs.Files }\nfn Guard.drop(move self) { _ = early() }",
		"type Guard = resource { files fs.Files }\nfn Guard.drop(move self) { _ = late() }\nfn late() -> Bool { host.files().exists(Path.fromString(\"/tmp\").unwrap()) }",
	} {
		src := "import fs from std/fs\nimport {Path} from std/path\n" + layout + "\nasync fn run(files: fs.Files) { let guard = Guard { files: files } }"
		out := checkBlocking(t, "single-thread-event-loop", src).Render()
		if !strings.Contains(out, "E1320") {
			t.Errorf("drop summary stale:\n%s\n%s", src, out)
		}
	}
}

func TestPureCallerMutationContract(t *testing.T) {
	t.Parallel()
	reject := map[string]string{
		"scalar":  "pure fn bump(n: &mut Int) { *n += 1 }\nlet mut n = 0\nbump(&mut n)",
		"array":   "pure fn change(a: &mut Array[Int]) { a.push(7) }\nlet mut a = Array.empty[Int]()\nchange(&mut a)",
		"builder": "import {StringBuilder} from std/text\npure fn change(b: &mut StringBuilder) { b.push(\"x\") }\nlet mut b = StringBuilder.new()\nchange(&mut b)",
		"self":    "type R = { pub mut value Int }\npure fn R.bump(mut self) { self.value += 1 }\nlet mut r = R { value: 0 }\nr.bump()",
		"helper":  "type R = { pub mut value Int }\nfn R.bump(mut self) { self.value += 1 }\npure fn change(r: &mut R) { r.bump() }\nlet mut r = R { value: 0 }\nchange(&mut r)",
	}
	for name, src := range reject {
		out := checkBlocking(t, "", src).Render()
		if !strings.Contains(out, "E904") {
			t.Errorf("%s: expected E904 caller-mutation, got:\n%s", name, out)
		}
	}
	accept := map[string]string{
		"local":   "pure fn f() -> Int { let mut v = 0\n v += 1\n v }",
		"builder": "import {StringBuilder} from std/text\npure fn f() -> String! { let mut b = StringBuilder.new()\n b.push(\"x\")\n b.freeze() }",
	}
	for name, src := range accept {
		if out := checkBlocking(t, "", src).Render(); out != "" {
			t.Errorf("%s: fresh local should stay pure, got:\n%s", name, out)
		}
	}
}

func TestConstPatternKeysByValue(t *testing.T) {
	t.Parallel()
	const src = `
const T: Bool = true
const F: Bool = false
fn f(b: Bool) -> Int {
    match b { T -> 1, F -> 2 }
}
fn main() -> Void { print "${f(true)} ${f(false)}" }
`
	if out := checkBlocking(t, "", src).Render(); strings.Contains(out, "E814") {
		t.Errorf("const Bool patterns should be exhaustive, got:\n%s", out)
	}
}

func TestConstPatternMissingCaseStillRejected(t *testing.T) {
	t.Parallel()
	const src = `
const T: Bool = true
fn f(b: Bool) -> Int {
    match b { T -> 1 }
}
fn main() -> Void { print "${f(false)}" }
`
	if out := checkBlocking(t, "", src).Render(); !strings.Contains(out, "E814") {
		t.Errorf("uncovered false should stay E814, got:\n%s", out)
	}
}

func TestConstPatternOverlapIsRedundant(t *testing.T) {
	t.Parallel()
	const src = `
const T: Bool = true
fn f(b: Bool) -> Int {
    match b { true -> 1, T -> 2, false -> 3 }
}
fn main() -> Void { print "${f(true)}" }
`
	if out := checkBlocking(t, "", src).Render(); !strings.Contains(out, "W801") {
		t.Errorf("const repeating true should be W801, got:\n%s", out)
	}
}

func TestHTTPHandlerCallbackReachesServe(t *testing.T) {
	t.Parallel()
	const src = `
import fs from std/fs
import {Path} from std/path
import net from std/net
import http from std/net/http

let marker = 0

fn handler(req: http.Request) -> http.Response! {
    let path = Path.fromString("/tmp/kigumi-blocking-probe")?
    let body = host.files().read(path)?
    http.Response.ofText(200, body)
}

async fn serve(listener: net.Listener, stop: http.Shutdown) -> Void! {
    let server = http.Server.new(handler, (line) => {})
    (await server.serve(listener, stop))?
}
`
	if out := checkBlocking(t, "single-thread-event-loop", src).Render(); !strings.Contains(out, "E1320") {
		t.Errorf("http handler callback should reach serve, got:\n%s", out)
	}
	if out := checkBlocking(t, "", src).Render(); !strings.Contains(out, "W1320") {
		t.Errorf("http handler callback should warn under hosted, got:\n%s", out)
	}
}

func TestConditionEffectsInvalidateNarrowing(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"and": `type K = A | B | C
fn main() -> Void {
    let mut x: K = A
    if x is A && { x = B; true } {
        let s = match x { A -> "A" }
        print s
    }
}`,
		"payload": `type K = A(Int) | B
fn main() -> Void {
    let mut x: K = A(7)
    if x is A(n) && { x = B; n > 0 } {
        let s = match x { A(m) -> "A${m}" }
        print s
    }
}`,
		"else": `type K = A | B | C
fn main() -> Void {
    let mut x: K = A
    if x is A {
        if { x = B; false } { } else {
            let s = match x { A -> "A" }
            print s
        }
    }
}`,
	}
	for name, src := range cases {
		if out := checkBlocking(t, "", src).Render(); !strings.Contains(out, "E814") {
			t.Errorf("%s: expected E814, got:\n%s", name, out)
		}
	}
}

// An interface dispatch has no direct callee: a generic witness and an
// existential receiver must both report the blocking operation their concrete
// implementation reaches, and a known non-blocking implementation must stay quiet.
func TestBlockingReachesInterfaceDispatch(t *testing.T) {
	t.Parallel()
	const decls = `
import fs from std/fs
import {Path} from std/path
interface Probe {
    fn probe(self) -> Bool
}
type Blocker = { pub n Int }
fn Blocker.probe(self) -> Bool {
    host.files().exists(Path.fromString("/tmp").unwrap())
}
type Safe = { pub n Int }
fn Safe.probe(self) -> Bool { true }
fn viaGeneric[T: Probe](p: T) -> Bool { p.probe() }
`
	reject := map[string]string{
		"existentialLet":   "async fn run(b: Blocker) -> Bool { let p: Probe = b\n p.probe() }",
		"existentialParam": "async fn run(p: Probe) -> Bool { p.probe() }\nfn call(b: Blocker) -> Bool { let p: Probe = b\n p.probe() }",
		"generic":          "async fn run(b: Blocker) -> Bool { viaGeneric(b) }",
	}
	for name, body := range reject {
		out := checkBlocking(t, "single-thread-event-loop", decls+body).Render()
		if !strings.Contains(out, "E1320") {
			t.Errorf("%s: expected E1320, got:\n%s", name, out)
		}
		if !strings.Contains(out, "calls `exists`") {
			t.Errorf("%s: expected the chain to reach the blocking primitive, got:\n%s", name, out)
		}
	}
	accept := map[string]string{
		"concreteSafe":    "async fn run(s: Safe) -> Bool { s.probe() }",
		"existentialSafe": "async fn run(b: Safe) -> Bool { let p: Probe = b\n p.probe() }",
		"genericSafe":     "async fn run(s: Safe) -> Bool { viaGeneric(s) }",
	}
	for name, body := range accept {
		out := checkBlocking(t, "single-thread-event-loop", decls+body).Render()
		if out != "" {
			t.Errorf("%s: expected no diagnostic, got:\n%s", name, out)
		}
	}
	hosted := checkBlocking(t, "", decls+"async fn run(b: Blocker) -> Bool { viaGeneric(b) }").Render()
	if !strings.Contains(hosted, "W1320") {
		t.Errorf("hosted profile: expected W1320, got:\n%s", hosted)
	}
}
