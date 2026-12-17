package sem_test

import (
	"fmt"
	"strings"
	"testing"
)

func TestTaskContainerGenericHelpers(t *testing.T) {
	t.Parallel()
	for _, constructor := range []string{"sync.Mutex.new(x)", "alloc.Shared.new(x)", "sync.channel[T](1)"} {
		for _, value := range []string{"1", "task.spawn(leaf())"} {
			t.Run(constructor+value, func(t *testing.T) {
				src := `import sync from std/sync
import alloc from std/alloc
import task from std/task
async fn leaf() -> Int { 1 }
fn hide[T: Send](x: T) { let _ = ` + constructor + ` }
fn forward[T: Send](x: T) { hide(x) }
fn ordinary() { forward(1) }
async fn root() -> Int { forward(` + value + `); 0 }
`
				r := checkArgon(t, src)
				if value == "1" {
					if r.HasErrors() {
						t.Fatal(r.Render())
					}
					return
				}
				requireOwnershipError(t, r, "E2204")
			})
		}
	}
}

func TestTaskContainerAliases(t *testing.T) {
	t.Parallel()
	for _, carrier := range []string{"sync.Mutex", "sync.Sender", "sync.Receiver", "alloc.Shared"} {
		for _, value := range []string{"Int", "task.Task[Int]"} {
			t.Run(carrier+value, func(t *testing.T) {
				r := checkArgon(t, `import sync from std/sync
import alloc from std/alloc
import task from std/task
type Alias[T] = alias `+carrier+`[T]
type Nested[T] = alias Alias[T]
fn accept(value: Nested[`+value+`]) {}
`)
				if value == "Int" {
					if r.HasErrors() {
						t.Fatal(r.Render())
					}
					return
				}
				requireOwnershipError(t, r, "E2204")
			})
		}
	}
}

func TestTaskContainerSiblingPaths(t *testing.T) {
	t.Parallel()
	for _, depth := range []int{31, 32, 33, 40} {
		for _, inner := range []bool{false, true} {
			t.Run(fmt.Sprint(depth, inner), func(t *testing.T) {
				held := "task.Task[Int]"
				if inner {
					held = "sync.Mutex[" + held + "]"
				}
				typ := strings.Repeat("Plain[", depth) + held + strings.Repeat("]", depth)
				r := checkArgon(t, `import sync from std/sync
import task from std/task
type Plain[T] = { value T, lock sync.Mutex[Int] }
fn accept(value: `+typ+`) {}
`)
				if !inner {
					if r.HasErrors() {
						t.Fatal(r.Render())
					}
					return
				}
				requireOwnershipError(t, r, "E2204")
			})
		}
	}
}

func TestTaskGenericMethodFuture(t *testing.T) {
	t.Parallel()
	const base = `import task from std/task
type Holder[T] = { value T }
async fn Holder[T].later[U](self, other: U) -> Int { 1 }
async fn work(h: Holder[task.Task[Int]]) -> Int { %s; 0 }
`
	for _, tc := range []struct{ expr, code string }{
		{"let f = h.later(1)", "E2203"},
		{"let result = await h.later(1)", ""},
	} {
		t.Run(tc.expr, func(t *testing.T) {
			r := checkArgon(t, fmt.Sprintf(base, tc.expr))
			if tc.code == "" {
				if r.HasErrors() {
					t.Fatal(r.Render())
				}
				return
			}
			requireOwnershipError(t, r, tc.code)
		})
	}
}

func TestTaskInterfaceTypeArguments(t *testing.T) {
	t.Parallel()
	r := checkArgon(t, `import alloc from std/alloc
import task from std/task
interface Boxed[T] { fn tag(self) -> Int }
type IntBox = { n Int }
fn IntBox.tag(self) -> Int { self.n }
fn unknownTarget[T]() -> Boxed[T] { IntBox { n: 1 } }
type Value[T] = { value T }
fn Value[T].tag(self) -> Int { 0 }
fn fixedTarget[T](value: T) -> Boxed[String] { Value { value:value } }
type TaskBox = { t task.Task[Int] }
fn TaskBox.tag(self) -> Int { 0 }
fn boxed(t: task.Task[Int]) -> Boxed[task.Task[Int]] { TaskBox { t: t } }
fn good() { let x: Boxed[Int] = IntBox { n: 1 }; let _ = alloc.Shared.new(x) }
`)
	if r.HasErrors() {
		t.Fatal(r.Render())
	}
}

func TestTaskContainerGenericForwarding(t *testing.T) {
	t.Parallel()
	for _, value := range []string{"1", "task.spawn(leaf())"} {
		t.Run(value, func(t *testing.T) {
			var src strings.Builder
			src.WriteString("import sync from std/sync\nimport task from std/task\nasync fn leaf() -> Int { 1 }\n")
			src.WriteString("fn level0[T: Send](x: T) { let _ = sync.Mutex.new(x) }\n")
			for i := 1; i <= 8; i++ {
				fmt.Fprintf(&src, "fn level%d[T: Send](x: T) { level%d(x) }\n", i, i-1)
			}
			fmt.Fprintf(&src, "async fn root() -> Int { level8(%s); 0 }\n", value)
			r := checkArgon(t, src.String())
			if value == "1" {
				if r.HasErrors() {
					t.Fatal(r.Render())
				}
				return
			}
			requireOwnershipError(t, r, "E2204")
		})
	}
}

func TestTaskContainerRecursivePaths(t *testing.T) {
	t.Parallel()
	for _, value := range []string{"Int", "task.Task[Int]"} {
		t.Run(value, func(t *testing.T) {
			r := checkArgon(t, `import sync from std/sync
import task from std/task
type Branch[T] = { children Array[Branch[T]], cell sync.Mutex[T] }
fn accept(x: Branch[`+value+`]) {}
`)
			if value == "Int" {
				if r.HasErrors() {
					t.Fatal(r.Render())
				}
				return
			}
			requireOwnershipError(t, r, "E2204")
		})
	}
}

func TestTaskContainerGenericCallForms(t *testing.T) {
	t.Parallel()
	for _, call := range []string{
		"let f = hide[task.Task[Int]]; f(t)",
		"let h = Helper { n: 0 }; h.hide(1, t)",
	} {
		t.Run(call, func(t *testing.T) {
			r := checkArgon(t, `import alloc from std/alloc
import task from std/task
fn hide[T](x: T) { let _ = alloc.Shared.new(x) }
type Helper[T] = { n T }
fn Helper[T].hide[U, V](self, other: U, x: V) { hide(x) }
fn bad(t: task.Task[Int]) { `+call+` }
`)
			requireOwnershipError(t, r, "E2204")
		})
	}
}

func TestTaskInterfaceContainerPaths(t *testing.T) {
	t.Parallel()
	for _, target := range []string{"Int", "String"} {
		t.Run(target, func(t *testing.T) {
			r := checkArgon(t, `import alloc from std/alloc
import task from std/task
interface Boxed[T] { fn tag(self) -> Int }
type Value[T] = { value T }
fn Value[T].tag(self) -> Int { 0 }
fn boxed[T](value: T) -> Boxed[T] { Value { value:value } }
fn taskBox(t: task.Task[Int]) -> Boxed[task.Task[Int]] { boxed(t) }
type TaskBox = { t task.Task[Int] }
fn TaskBox.tag(self) -> Int { 0 }
fn otherBox(t: task.Task[Int]) -> Boxed[String] { TaskBox { t:t } }
type Slot[T] = { value alloc.Shared[T] }
type Pair[A, B] = { a Slot[A], b Slot[B] }
fn accept(value: Pair[Boxed[Int], Boxed[`+target+`]]) {}
`)
			if target == "Int" {
				if r.HasErrors() {
					t.Fatal(r.Render())
				}
				return
			}
			requireOwnershipError(t, r, "E2204")
		})
	}
}
