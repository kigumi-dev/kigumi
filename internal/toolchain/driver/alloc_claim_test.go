package driver_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/toolchain/driver"
)

func checkAllocClaim(t *testing.T, main string) string {
	t.Helper()
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "mod.kg"), []byte("Module {\n    name: \"allocclaim\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n"), 0o644)
	os.WriteFile(filepath.Join(root, "main.kg"), []byte(main), 0o644)
	std, _ := filepath.Abs("../../../std")
	m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std})
	if err != nil {
		t.Fatal(err)
	}
	res, err := driver.Check(m)
	if err != nil {
		t.Fatal(err)
	}
	return res.Render()
}

const directCallbackSrc = `type Point = {
    pub x Int
    pub y Int
}

fn keep[T](v: T) -> T {
    v
}

fn span(p: Point) -> Int {
    let q = keep(p)
    q.y - q.x
}

fn main() -> Void! {
    print "${span(Point { x: 1, y: 2 })}"
}
`

func TestAllocFreeAcceptsAnInstantiatedCall(t *testing.T) {
	t.Parallel()
	out := checkAllocClaim(t, directCallbackSrc)
	if strings.Contains(out, "error") {
		t.Fatalf("expected the instantiated call to pass, got:\n%s", out)
	}
}

func TestBoxingSiteMakesTheSummaryAllocate(t *testing.T) {
	t.Parallel()
	wantAllocFree(t, `type Point = {
    pub x Int
    pub y Int
}

fn keep['a](p: &'a Point) -> &'a Point { p }

fn span(p: Point) -> Int {
    keep(&p).y
}

fn main() -> Void! {
    print "${span(Point { x: 1, y: 2 })}"
}
`, map[string]bool{"span": false})
}

// An allocation-free body that builds an aggregate and reads it back never reaches
// a reference slot, so nothing is rejected.
func TestAllocFreeKeepsALocalAggregate(t *testing.T) {
	t.Parallel()
	out := checkAllocClaim(t, `type Point = {
    pub x Int
    pub y Int
}

fn span(p: Point) -> Int {
    p.y - p.x
}

fn main() -> Void! {
    print "${span(Point { x: 1, y: 2 })}"
}
`)
	if strings.Contains(out, "error") {
		t.Fatalf("expected a local aggregate to stay allocation-free, got:\n%s", out)
	}
}

func TestAllocFreeAcceptsInstantiatedLiteralsAndClosures(t *testing.T) {
	t.Parallel()
	out := checkAllocClaim(t, `type Point = {
    pub x Int
    pub y Int
}

fn ident[T](v: T) -> Int { 0 }

fn Point.keep[T](self, v: T) -> T { v }

fn applyGen[F: Fn[fn(Int) -> Bool]](f: F) -> Bool { f(1) }

fn literals() -> Int {
    ident(Some(1)) + ident((1, 2))
}

fn method(p: Point) -> Point {
    p.keep(p)
}

fn closure(n: Int) -> Bool {
    applyGen((x: Int) => x + n > 0)
}

fn main() -> Void! {
    print "${literals()} ${method(Point { x: 1, y: 2 }).y} ${closure(2)}"
}
`)
	if strings.Contains(out, "error") {
		t.Fatalf("expected every instantiated call to pass, got:\n%s", out)
	}
}

func TestAllocFreeKeepsAWideRecursionInstantiated(t *testing.T) {
	t.Parallel()
	out := checkAllocClaim(t, `type Wide = {
    pub a Int
    pub b Int
    pub c Int
}

fn down[T](x: T, n: Int) -> T {
    if n == 0 { x } else { down(x, n - 1) }
}

fn outer[T](x: T, n: Int) -> T {
    down(x, n)
}

fn isEven[T](x: T, n: Int) -> Bool {
    if n == 0 { true } else { isOdd(x, n - 1) }
}

fn isOdd[T](x: T, n: Int) -> Bool {
    if n == 0 { false } else { isEven(x, n - 1) }
}

fn run(w: Wide, n: Int) -> Int {
    down(w, n).c
}

fn nested(w: Wide, n: Int) -> Int {
    outer(w, n).c
}

fn parity(w: Wide, n: Int) -> Bool {
    isEven(w, n)
}

fn main() -> Void! {
    let w = Wide { a: 1, b: 2, c: 3 }
    print "${run(w, 4)} ${nested(w, 5)} ${parity(w, 7)}"
}
`)
	if out != "" {
		t.Fatalf("expected the allocation-free callers to keep their instantiations, got:\n%s", out)
	}
}
