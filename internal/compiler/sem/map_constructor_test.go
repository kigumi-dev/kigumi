package sem_test

import (
	"strings"
	"testing"
)

func TestMapAssociatedConstructors(t *testing.T) {
	t.Parallel()
	const src = `import {Map} from std/map

fn make[K: Eq + Hash, V]() -> Map[K, V] {
    Map.empty[K, V]()
}

fn main() {
    let explicit = Map.empty[Int, String]()
    let inferred: Map[String, Int] = Map.empty()
    let fallible: Result[Map[Int, String], AllocError] = Map.tryEmpty()
    let constructor: fn() -> Map[Int, String] = Map.empty[Int, String]
    let moveOnly = Map.tryEmpty[Int, Array[Int]]()
    _ = explicit
    _ = inferred
    _ = fallible
    _ = constructor()
    _ = moveOnly
    _ = make[Int, String]()
}
`
	if got := checkBlocking(t, "", src); got.HasErrors() {
		t.Fatal(got.Render())
	}
}

func TestMapAssociatedConstructorsRequireHashableKeys(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"empty", "tryEmpty"} {
		t.Run(name, func(t *testing.T) {
			src := `import {Map} from std/map

type Key = resource { value Int }
fn Key.drop(move self) {}
fn main() { _ = Map.` + name + `[Key, Int]() }
`
			got := checkBlocking(t, "", src)
			if out := got.Render(); !got.HasErrors() || !strings.Contains(out, "E300") || !strings.Contains(out, "Hash") {
				t.Fatalf("expected a Hash constraint error, got:\n%s", out)
			}
		})
	}
}

func TestMapAssociatedConstructorAllocationProfile(t *testing.T) {
	t.Parallel()
	const prefix = "import {Map} from std/map\n\n"
	if got := checkRecoverableOnly(t, prefix+"_ = Map.tryEmpty[Int, Int]()\n"); got.HasErrors() {
		t.Fatalf("tryEmpty must pass recoverable-only:\n%s", got.Render())
	}
	got := checkRecoverableOnly(t, prefix+"_ = Map.empty[Int, Int]()\n")
	if !got.HasErrors() || !strings.Contains(got.Render(), "recoverable-only") {
		t.Fatalf("empty must retain its allocation failure contract:\n%s", got.Render())
	}
}
