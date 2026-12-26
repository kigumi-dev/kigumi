package borrow

import (
	"fmt"
	"strings"
	"testing"
)

// taskTreeSource is a generic tree drawn by draw, which runs the fn value of a `Sized` node on the node it builds and
// re-enters itself through a closure each of n handlers hands to a bodiless `Box.with`; spawner makes Tasks exist.
func taskTreeSource(n int, fnType string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "import alloc from std/alloc\nimport task from std/task\n\ntype Node[M] =\n    | Leaf(m: M)\n    | Sized(build: %s(Int) -> Node[M])\n", fnType)
	for i := range n {
		fmt.Fprintf(&b, "    | H%d(kid: alloc.Box[Node[M]])\n", i)
	}
	b.WriteString("\nfn draw[M](n: &Node[M], w: Int) -> Int {\n    match n {\n        Leaf(_) -> w\n        Sized(build) -> {\n            let child = build(w)\n            draw(&child, w)\n        }\n")
	for i := range n {
		fmt.Fprintf(&b, "        H%d(kid) -> h%d(kid, w)\n", i, i)
	}
	b.WriteString("    }\n}\n")
	for i := range n {
		fmt.Fprintf(&b, "\nfn h%d[M](kid: &alloc.Box[Node[M]], w: Int) -> Int {\n    kid.with((n: &Node[M]) => draw(n, w + %d))\n}\n", i, i)
	}
	b.WriteString(`
async fn spawner[M](work: Future[M]) -> M {
    let t = task.spawn(work)
    await t
}

fn main() {
    let n = Node.H0(alloc.Box.new(Node.Leaf(1)))
    if draw(&n, 2) > 0 {
        print("ok")
    }
}
`)
	return b.String()
}

// A `Sized` fn value of unknown origin may start a Task holding the node it is read from, and draw drops the node it
// builds. Every body in the recursion passes that escape on, so none may leave the report to another.
func TestTaskFateRecursionReportsUnknownCallee(t *testing.T) {
	p, _ := srcProgram(t, taskTreeSource(1, "fn"))
	out := p.Render()
	for _, pos := range []string{"14:13", "21:31", "31:8"} {
		for _, msg := range []string{boundTaskMsg, detachedTaskMsg} {
			if want := "error[E2331]: " + msg + "\n  --> main/main.kg:" + pos; !strings.Contains(out, want) {
				t.Errorf("missing %q in:\n%s", want, out)
			}
		}
	}
}

// A `pure fn` value with no callable parameter starts no Task, so the same recursion checks clean; one handed a
// callback may run it, so it stays unknown.
func TestTaskFatePureCalleeStartsNoTask(t *testing.T) {
	p, _ := srcProgram(t, taskTreeSource(1, "pure fn"))
	if p.HasErrors() {
		t.Fatal(p.Render())
	}
	src := strings.Replace(taskTreeSource(1, "pure fn"), "pure fn(Int) -> Node[M]", "pure fn(Int, pure fn(Int) -> Int) -> Node[M]", 1)
	p, _ = srcProgram(t, strings.Replace(src, "build(w)", "build(w, (x: Int) => x)", 1))
	if want := "error[E2331]: " + detachedTaskMsg + "\n  --> main/main.kg:14:13"; !strings.Contains(p.Render(), want) {
		t.Errorf("missing %q in:\n%s", want, p.Render())
	}
}

// One recursive component of n+2 bodies settles its task fates in rounds linear in n.
func TestTaskFateRoundsGrowLinearly(t *testing.T) {
	for _, n := range []int{10, 50, 200} {
		p, _ := srcProgram(t, taskTreeSource(n, "fn"))
		st := New(p.input, nil)
		start := cpuTime()
		for _, f := range p.Funcs {
			(&borrowCheck{p: p.input, state: st, f: f, reported: map[reportKey]int{}}).checkTaskJoins()
		}
		took := cpuTime() - start
		runs := st.taskFates.runs
		t.Logf("n=%d: %d summary rounds, %v of CPU", n, runs, took)
		if runs > 4*(n+2) {
			t.Errorf("n=%d: %d summary rounds", n, runs)
		}
	}
}

// Walking the types of n handlers reads each instantiated declaration once, so the cache stays linear in n.
func TestTypeWalkPartsAreCachedPerType(t *testing.T) {
	const n = 50
	src := taskTreeSource(n, "fn")
	src = src[:strings.Index(src, "async fn spawner")] + src[strings.Index(src, "fn main"):]
	p, _ := srcProgram(t, src)
	st := New(p.input, nil)
	for _, f := range p.Funcs {
		analyzeBorrows(st, f)
	}
	if len(st.declParts) == 0 {
		t.Fatal("no declaration was walked")
	}
	if got, limit := len(st.declParts), 8*(n+8); got > limit {
		t.Errorf("%d cached declarations, want at most %d", got, limit)
	}
}
