package sem_test

import (
	"strings"
	"testing"
)

func TestStringNumericAndArrayMethodConveniences(t *testing.T) {
	t.Parallel()
	const src = `import array from std/array
import math from std/math
import text from std/text

fn main() {
    let s = "  -42 "
    let parsed: Int? = s.parseInt()
    let same: Int? = text.parseInt(s)
    let replaced = s.replace("-", "+")
    let sameReplace = text.replace(s, "-", "+")
    let tried = s.tryReplace("-", "+")
    let sameTry = text.tryReplace(s, "-", "+")
    let xs = Array.of("a", "b")
    let joined = xs.join(",")
    let sameJoined = array.join(&xs, ",")
    let triedJoin = xs.tryJoin(",")
    let sameTryJoin = array.tryJoin(&xs, ",")
    let absInt = (-7).abs()
    let absSame = math.abs(-7)
    let absFloat = (-0.0).abs()
    let absFloatSame = math.abs(-0.0)
    let minInt = (3).min(5)
    let maxInt = (3).max(5)
    let minSame = math.min(3, 5)
    let maxSame = math.max(3, 5)
    let minFloat = (2.0).min(1.0)
    let maxFloat = (2.0).max(1.0)
    let mut ints = Array.of(3, 1, 2)
    let sorted = ints.sorted()
    let sortedBy = ints.sortedBy((a: &Int, b: &Int) => a.compareTo(b))
    let trySorted = ints.trySorted()
    let trySortedBy = ints.trySortedBy((a: &Int, b: &Int) => a.compareTo(b))
    let mut copied = Array.of(3, 1, 2)
    ints.sort()
    copied.sortBy((a: &Int, b: &Int) => a.compareTo(b))
    let trySort = ints.trySort()
    let trySortBy = ints.trySortBy((a: &Int, b: &Int) => a.compareTo(b))
    _ = parsed || 0
    _ = same || 0
    _ = replaced
    _ = sameReplace
    _ = tried
    _ = sameTry
    _ = joined
    _ = sameJoined
    _ = triedJoin
    _ = sameTryJoin
    _ = absInt
    _ = absSame
    _ = absFloat
    _ = absFloatSame
    _ = minInt
    _ = maxInt
    _ = minSame
    _ = maxSame
    _ = minFloat
    _ = maxFloat
    _ = sorted
    _ = sortedBy
    _ = trySorted
    _ = trySortedBy
    _ = trySort
    _ = trySortBy
}
`
	if res := checkArgon(t, src); res.HasErrors() {
		t.Fatal(res.Render())
	}
}

func TestConcreteReceiverMethods(t *testing.T) {
	t.Parallel()
	const src = `type Box[T] = { pub v T }
type Other = alias String

fn Box[String].label(self) -> String { self.v }
fn Box[Other].tag(self) -> String { self.v }
fn Box[String].onlyString(self) -> Int { 1 }
fn Box[Int].onlyString(self) -> Int { 2 }

interface Tag {
    fn tag(self) -> String
}

fn needTag[T: Tag](x: T) -> String { x.tag() }

fn main() {
    let a: Box[String] = Box { v: "x" }
    let b: Box[Int] = Box { v: 3 }
    let _ = a.label()
    let _ = a.tag()
    let _ = needTag(a)
    let _ = a.onlyString()
    let _ = b.onlyString()
    let xs = Array.of("a", "b")
    let _ = xs.join(",")
    let _ = xs.tryJoin(",")
}
`
	if res := checkArgon(t, src); res.HasErrors() {
		t.Fatal(res.Render())
	}
}

func TestConcreteReceiverRejections(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, src, want string
	}{
		{"array element mismatch", `fn f(xs: &Array[Int]) { _ = xs.join(",") }`, "E510"},
		{"generic wrapper cannot reach", `fn wrap[T](xs: Array[T]) -> String { xs.join(",") }`, "E510"},
		{"foreign concrete receiver", `fn Array[String].zz(self) -> Int { 1 }`, "E229"},
		{"mixed generic and concrete", `type Pair[A, B] = { pub a A, pub b B }
fn Pair[String, B].bad(self) -> Int { 1 }`, "E232"},
		{"duplicate concrete receiver", `type Box[T] = { pub v T }
fn Box[String].tag(self) -> String { self.v }
fn Box[String].tag(self) -> String { self.v }`, "E249"},
		{"nonapplicable interface", `type Box[T] = { pub v T }
fn Box[String].tag(self) -> String { self.v }
interface Tag { fn tag(self) -> String }
fn needTag[T: Tag](x: T) -> String { x.tag() }
fn main() { let b: Box[Int] = Box { v: 1 }; _ = needTag(b) }`, "E300"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			out := checkArgon(t, tc.src).Render()
			if !strings.Contains(out, tc.want) {
				t.Fatalf("want %s, got:\n%s", tc.want, out)
			}
		})
	}
}

func TestArrayCallbacksAcceptFnMut(t *testing.T) {
	t.Parallel()
	const src = `type Res = resource { pub n Int }
fn Res.drop(move self) {}

fn main() {
    let xs = Array.of(1, 2, 3)
    let mut calls = 0
    let mapped = xs.map((x: &Int) => { calls = calls + 1; x + calls })
    let filtered = xs.filter((x: &Int) => { calls = calls + 1; x > 1 })
    let cloned = xs.cloneWith((x: &Int) => { calls = calls + 1; x * 2 })
    let tryMapped = xs.tryMap((x: &Int) => { calls = calls + 1; x * 3 })
    let tryFiltered = xs.tryFilter((x: &Int) => { calls = calls + 1; x < 3 })
    let tryCloned = xs.tryCloneWith((x: &Int) => { calls = calls + 1; x })
    let r = Res { n: 4 }
    let moved = xs.map(move (x: &Int) => r.n + x)
    _ = mapped
    _ = filtered
    _ = cloned
    _ = tryMapped
    _ = tryFiltered
    _ = tryCloned
    _ = moved
    _ = calls
}
`
	if res := checkArgon(t, src); res.HasErrors() {
		t.Fatal(res.Render())
	}
}

func TestArrayCallbacksRejectNonMutContracts(t *testing.T) {
	t.Parallel()
	cases := []struct{ name, src, want string }{
		{"fnonce-only capture", `type Res = resource { pub n Int }
fn Res.take(move self) -> Int { self.n }
fn main() {
    let xs = Array.of(1, 2)
    let r = Res { n: 3 }
    let _ = xs.map(move (x: &Int) => x + r.take())
}`, "FnMut"},
		{"push during map", `fn main() {
    let mut xs = Array.of(1, 2)
    let _ = xs.map((x: &Int) => { xs.push(*x); x })
}`, "E"},
		{"borrowed element escapes", `fn main() {
    let xs = Array.of(1, 2)
    let _ = xs.map((x: &Int) => x)
}`, "E"},
		{"sort captures receiver", `fn main() {
    let mut xs = Array.of(3, 1)
    xs.sortBy((a: &Int, b: &Int) => { let _ = xs.len(); a.compareTo(b) })
}`, "E"},
		{"map while aliased", `fn main() {
    let mut xs = Array.of(1, 2)
    let r = &mut xs
    let _ = r.map((x: &Int) => { xs.push(*x); x })
}`, "E"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			out := checkArgon(t, tc.src).Render()
			if !strings.Contains(out, tc.want) {
				t.Fatalf("want an error containing %q, got:\n%s", tc.want, out)
			}
		})
	}
}
