package sem_test

import (
	"strings"
	"testing"

	"kigumi/internal/compiler/sem"
	"kigumi/internal/toolchain/contract/schema"
)

func TestTaskEscapeDeepLocalWrappers(t *testing.T) {
	t.Parallel()
	for _, wrapper := range []string{"Plain", "Option", "Array"} {
		t.Run(wrapper, func(t *testing.T) {
			t.Parallel()
			typ := strings.Repeat(wrapper+"[", 40) + "task.Task[Int]" + strings.Repeat("]", 40)
			src := "import task from std/task\ntype Plain[T] = { value T }\nfn fine(value: " + typ + ") {}\nfn main() {}\n"
			r := sem.CheckWith(buildModule(t, fixture{sections: []section{{name: "src", body: src}}}), schema.GenerateDerive)
			if r.HasErrors() {
				t.Fatal(r.Render())
			}
		})
	}
}

func TestTaskEscapeNestedMutex(t *testing.T) {
	t.Parallel()
	const src = `import {Mutex} from std/sync
import task from std/task
import time from std/time

async fn grandchild() -> Int {
    await task.sleep(time.Duration.millis(50))
    7
}

async fn child(outer: Mutex[Mutex[task.Task[Int]?]?]) -> Int {
    let inner = Mutex.new(Some(task.spawn(grandchild())))
    outer.withLock((o) => { *o = Some(inner) })
    0
}

async fn root() -> Int {
    let outer: Mutex[Mutex[task.Task[Int]?]?] = Mutex.new(None)
    _ = await task.spawn(child(outer))
    let escaped = outer.withLock((o) => if o is Some(m) { m.withLock((s) => s is Some(_)) } else { false })
    print "task handle outside its scope: ${escaped}"
    0
}

fn main() {}
`
	for _, handles := range []bool{true, false} {
		name, body := "task", src
		if !handles {
			name = "value"
			body = strings.ReplaceAll(body, "task.Task[Int]", "Int")
			body = strings.ReplaceAll(body, "task.spawn(grandchild())", "7")
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := sem.CheckWith(buildModule(t, fixture{sections: []section{{name: "src", body: body}}}), schema.GenerateDerive)
			if !handles {
				if r.HasErrors() {
					t.Fatal(r.Render())
				}
				return
			}
			want := "error[E2204]: `Mutex[Task[Int]?]?` holds a `Task` handle and cannot be stored in `Mutex`"
			if !strings.Contains(r.Render(), want) {
				t.Fatalf("nested task handle was not rejected at its outer mutex:\n%s", r.Render())
			}
		})
	}
}
