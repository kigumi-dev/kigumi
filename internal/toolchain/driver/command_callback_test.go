package driver_test

import (
	"bytes"
	"os/exec"
	"path/filepath"
	"testing"

	"kigumi/internal/toolchain/driver"
)

const commandCallbackSource = `type State = { pub mut value Int }
type Fault = { text String }
fn Fault.message(self) -> String { self.text }
type Command = {
    children Array[Command]
    declare fn(&mut State, &mut State) -> Void
    run fn(&State, &State) -> Array[String]!
}
fn configure(p: &mut State, cmd: &Command, opts: &mut State) {
    let declare = cmd.declare
    declare(p, opts)
    for child in &cmd.children { configure(p, child, opts) }
}
fn declare(p: &mut State, opts: &mut State) { p.value += 1; opts.value += 1 }
fn run(cmd: &Command, n: Int) -> Array[String]! {
    let opts = State { value: n }
    let ctx = State { value: 2 }
    (cmd.run)(&opts, &ctx)
}
fn handler(opts: &State, ctx: &State) -> Array[String]! {
    if opts.value < 0 { fail Fault { text: "failure" } }
    Array.of("${opts.value + ctx.value}")
}
let leaf = Command { children: Array.empty[Command](), declare: declare, run: handler }
let branch = Command { children: Array.of(leaf), declare: declare, run: handler }
let cmd = Command { children: Array.of(branch), declare: declare, run: handler }
let mut p = State { value: 0 }
let mut opts = State { value: 0 }
configure(&mut p, &cmd, &mut opts)
print "${p.value} ${opts.value}"
for line in run(&cmd, 1)? { print line }
if let Err(e) = run(&cmd, -1) { print e.message() }
`

func TestCommandCallbacksExecute(t *testing.T) {
	m := moduleOf(t, "command-callback", map[string]string{"main.kg": commandCallbackSource}, driver.LoadOptions{})
	const want = "3 3\n3\nfailure\n"
	t.Run("VM", func(t *testing.T) {
		var out, stderr bytes.Buffer
		code, err := driver.Run(m, &out, &stderr, nil)
		if err != nil || code != 0 || out.String() != want {
			t.Fatalf("run: %v exit %d, stdout %q\n%s", err, code, out.String(), stderr.String())
		}
	})
	t.Run("native", func(t *testing.T) {
		if testCompiler().CCompiler() == nil {
			t.Skip("no C compiler")
		}
		exe := filepath.Join(t.TempDir(), "command")
		var stderr bytes.Buffer
		if ok, err := testBuild(m, exe, &stderr); err != nil || !ok {
			t.Fatalf("build: %v\n%s", err, stderr.String())
		}
		out, err := exec.Command(exe).CombinedOutput()
		if err != nil || string(out) != want {
			t.Fatalf("run: %v, stdout %q", err, out)
		}
	})
}
