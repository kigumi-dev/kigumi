package borrow

import (
	"strings"
	"testing"
)

func TestCommandRecursiveCallbackCheck(t *testing.T) {
	const src = `type State = { pub mut value Int }
type Command = {
    children Array[Command]
    declare fn(&mut State, &mut State) -> Void
}
fn configure(p: &mut State, cmd: &Command, opts: &mut State) {
    (cmd.declare)(p, opts)
    for child in &cmd.children {
        configure(p, child, opts)
    }
}
fn declare(p: &mut State, opts: &mut State) { p.value += 1; opts.value += 1 }
let cmd = Command { children: Array.empty[Command](), declare: declare }
let mut p = State { value: 0 }
let mut opts = State { value: 0 }
configure(&mut p, &cmd, &mut opts)
`
	p, _ := srcProgram(t, src)
	if p.HasErrors() {
		t.Fatal(p.Render())
	}
}

func TestCommandCallbackResultDoesNotKeepArguments(t *testing.T) {
	const src = `type State = { pub value Int }
type Command = { run fn(&State, &State) -> Array[String] }
fn run(cmd: &Command) -> Array[String] {
    let opts = State { value: 1 }
    let ctx = State { value: 2 }
    (cmd.run)(&opts, &ctx)
}
fn handler(opts: &State, ctx: &State) -> Array[String] { Array.of("${opts.value + ctx.value}") }
let cmd = Command { run: handler }
print "${run(&cmd).len()}"
`
	for _, result := range []string{"Array[String]", "Array[String]!"} {
		t.Run(result, func(t *testing.T) {
			input := strings.ReplaceAll(src, "Array[String]", result)
			if strings.HasSuffix(result, "!") {
				input = strings.ReplaceAll(input, "run(&cmd).len()", "(run(&cmd)?).len()")
			}
			p, _ := srcProgram(t, input)
			if p.HasErrors() {
				t.Fatal(p.Render())
			}
		})
	}
}

func TestCommandCallbackFieldCopiesThroughBorrow(t *testing.T) {
	const src = `type State = { pub mut value Int }
type Command = { declare fn(&mut State, &mut State) -> Void }
fn configure(p: &mut State, cmd: &Command, opts: &mut State) {
    let f = cmd.declare
    f(p, opts)
}
fn declare(p: &mut State, opts: &mut State) { p.value += 1; opts.value += 1 }
let cmd = Command { declare: declare }
let mut p = State { value: 0 }
let mut opts = State { value: 0 }
configure(&mut p, &cmd, &mut opts)
`
	p, _ := srcProgram(t, src)
	if p.HasErrors() {
		t.Fatal(p.Render())
	}
}

func TestCommandCallbackBorrowedResultStillRejected(t *testing.T) {
	for _, tc := range []struct{ name, src string }{
		{"future", `type State = { value Int }
type Command = { run fn(&State) -> Future[Int] }
fn run(cmd: &Command) -> Future[Int] {
    let local = State { value: 1 }
    (cmd.run)(&local)
}
`},
		{"view", `type State = { value Int }
type View['a] = { value &'a State }
type Command['a] = { run fn(&'a State) -> View['a] }
fn run['a](cmd: &Command['a]) -> View['a] {
    let local = State { value: 1 }
    (cmd.run)(&local)
}
`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, _ := srcProgram(t, tc.src)
			if !strings.Contains(p.Render(), "error[E2331]") {
				t.Fatalf("local borrow escaped through callback result:\n%s", p.Render())
			}
		})
	}
}
