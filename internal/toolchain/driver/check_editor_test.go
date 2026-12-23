package driver_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/compiler/sem"
	"kigumi/internal/toolchain/driver"
)

const deferredBoxSrc = `type Point = {
    pub x Int
    pub y Int
}

fn size[T](v: &T) -> Int { 1 }

fn lend[T](v: T) -> Int { size(&v) }

fn keep['a](p: &'a Point) -> &'a Point { p }

fn span(p: Point) -> Int {
    lend(p) + keep(&p).y
}

fn main() -> Void! {
    print "${span(Point { x: 1, y: 2 })}"
}
`

func editorModule(t *testing.T, src string) *driver.Module {
	t.Helper()
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "mod.kg"), []byte("Module {\n    name: \"editor\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n"), 0o644)
	os.WriteFile(filepath.Join(root, "main.kg"), []byte(src), 0o644)
	std, _ := filepath.Abs("../../../std")
	m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestCheckForEditorSettlesADeferredBox(t *testing.T) {
	t.Parallel()
	only, err := driver.CheckOnly(editorModule(t, deferredBoxSrc))
	if err != nil || only.HasErrors() || !only.DefersAllocClaims() {
		t.Fatalf("the checker alone should leave the crossing pending: %v\n%s", err, only.Render())
	}
	res, err := driver.CheckForEditor(editorModule(t, deferredBoxSrc))
	if err != nil {
		t.Fatal(err)
	}
	out := res.Render()
	if res.HasErrors() {
		t.Fatalf("a box the built program keeps only makes the summary allocate, got:\n%s", out)
	}
	if want := checkAllocClaim(t, deferredBoxSrc); out != want {
		t.Errorf("the editor says\n%s\nbut `kigumi check` says\n%s", out, want)
	}
	for id := range res.Entities {
		if _, minted := res.InstanceOf(sem.EntityID(id)); minted {
			t.Fatalf("the editor's result holds the minted instantiation %s", res.Entity(sem.EntityID(id)).Name)
		}
	}
}

func TestCheckForEditorAcceptsAnInstantiatedCall(t *testing.T) {
	t.Parallel()
	res, err := driver.CheckForEditor(editorModule(t, directCallbackSrc))
	if err != nil || res.HasErrors() {
		t.Fatalf("expected the instantiated call to pass: %v\n%s", err, res.Render())
	}
}

const editorCopySrc = `type Nm = {
    pub name String
    pub mut n Int
}

fn hold(n: Nm) -> Nm {
    let m = n
    m
}

fn viaCaller(n: Nm) -> Nm {
    let m = n
    _ = hold(m)
    m
}

fn main() -> Void! {
    print "${viaCaller(Nm { name: "a", n: 1 }).n}"
}
`

func TestCheckForEditorMatchesCheckOnAPlannedCopy(t *testing.T) {
	t.Parallel()
	res, err := driver.CheckForEditor(editorModule(t, editorCopySrc))
	if err != nil {
		t.Fatal(err)
	}
	out := res.Render()
	if res.HasErrors() {
		t.Fatalf("a copy only makes the summary allocate, got:\n%s", out)
	}
	if want := checkAllocClaim(t, editorCopySrc); out != want {
		t.Errorf("the editor says\n%s\nbut `kigumi check` says\n%s", out, want)
	}
}

func TestCheckForEditorLeavesACopyFreeModuleAlone(t *testing.T) {
	t.Parallel()
	src := "fn add(a: Int, b: Int) -> Int {\n    a + b\n}\n\nfn main() -> Void! {\n    print \"${add(1, 2)}\"\n}\n"
	res, err := driver.CheckForEditor(editorModule(t, src))
	if err != nil || res.HasErrors() {
		t.Fatalf("expected a clean check: %v\n%s", err, res.Render())
	}
}

const editorBorrowSrc = `type Box = resource { pub mut n Int }
fn Box.drop(move self) -> Void {}
type Holder['a] = { pub mut r &'a mut Box }

fn f() -> Int {
    let mut a = Box { n: 1 }
    let mut b = Box { n: 10 }
    let mut h = Holder { r: &mut a }
    h.r = &mut b
    b.n = 100
    h.r.n
}

fn main() -> Void! {
    print "${f()}"
}
`

func TestCheckForEditorReportsOwnershipDiagnostic(t *testing.T) {
	t.Parallel()
	res, err := driver.CheckForEditor(editorModule(t, editorBorrowSrc))
	if err != nil {
		t.Fatal(err)
	}
	out := res.Render()
	if !strings.Contains(out, "error[E2198]") {
		t.Fatalf("the editor dropped the borrow diagnostic:\n%s", out)
	}
	if want := checkAllocClaim(t, editorBorrowSrc); out != want {
		t.Errorf("the editor says\n%s\nbut `kigumi check` says\n%s", out, want)
	}
}
