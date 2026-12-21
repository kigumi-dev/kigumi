package driver_test

import (
	"bytes"
	"os/exec"
	"strings"
	"testing"
	"time"

	"kigumi/internal/toolchain/driver"
)

const stdConvenienceSource = `type Item = { pub k Int, pub id Int }

fn main() {
    let s = "-42"
    print("${s.parseInt().unwrap()} ${"  -42  ".parseInt().unwrap()} ${s.replace("-", "+")} ${"a-b".tryReplace("-", "+").unwrap()} ${"aaa".replace("aa", "b")} ${"héllo".replace("é", "e")}")
    print("${"9223372036854775808".parseInt() is None} ${"-9223372036854775808".parseInt().unwrap()}")
    print("${(-7).abs()} ${(3).min(5)} ${(3).max(5)} ${(-2.5).abs()} ${(2.5).min(1.0)} ${(2.0).max(1.0)}")
    let xs = Array.of("a", "b", "c")
    print("${xs.join(",")} ${xs.tryJoin("-").unwrap()}")
    let mut ints = Array.of(3, 1, 2, 1)
    print("${ints[0]} ${ints[1]} ${ints[2]} ${ints[3]} ${ints.sorted()[0]} ${ints.sorted()[3]}")
    ints.sort()
    print("${ints[0]} ${ints[1]} ${ints[2]} ${ints[3]}")
    let mut items = Array.of(Item { k: 2, id: 0 }, Item { k: 1, id: 1 }, Item { k: 2, id: 2 })
    let copy = items.sortedBy((a: &Item, b: &Item) => a.k.compareTo(b.k))
    print("${copy[0].id} ${copy[1].id} ${copy[2].id} ${items[0].id}")
    items.sortBy((a: &Item, b: &Item) => a.k.compareTo(b.k))
    print("${items[0].id} ${items[1].id} ${items[2].id}")
}
`

const stdConvenienceOutput = "-42 -42 +42 a+b ba hello\ntrue -9223372036854775808\n7 3 5 2.5 1 2\na,b,c a-b-c\n3 1 2 1 1 3\n1 1 2 3\n1 0 2 0\n1 0 2\n"

const stdConcreteReceiverSource = `type Box[T] = { pub v T }
type Other = alias String

fn Box[String].label(self) -> String { self.v }
fn Box[Other].tag(self) -> String { self.v }

interface Tag {
    fn tag(self) -> String
}

fn need[T: Tag](x: T) -> String { x.tag() }

fn main() {
    let b = Box { v: "hi" }
    print("${b.label()} ${b.tag()} ${need(b)}")
    let xs = Array.of("a", "b")
    print("${xs.join("-")} ${xs.tryJoin("+").unwrap()}")
}
`

const stdConcreteReceiverOutput = "hi hi hi\na-b a+b\n"

const stdCallbacksAndSortSource = `type Res = resource { pub k Int }
fn Res.drop(move self) { print("drop ${self.k}") }

fn main() {
    let xs = Array.of(1, 2, 3)
    let mut calls = 0
    let a = xs.map((x: &Int) => { calls = calls + 1; *x + calls })
    print("${a[0]} ${a[1]} ${a[2]} ${calls}")
    let mut keepCalls = 0
    let b = xs.filter((x: &Int) => { keepCalls = keepCalls + 1; *x > 1 })
    print("${b.len()} ${keepCalls}")
    let mut cloneCalls = 0
    let c = xs.cloneWith((x: &Int) => { cloneCalls = cloneCalls + 1; *x * 2 })
    print("${c[0]} ${c[1]} ${c[2]} ${cloneCalls}")
    let mut tryCalls = 0
    let d = xs.tryMap((x: &Int) => { tryCalls = tryCalls + 1; *x + 1 }).unwrap()
    let e = xs.tryFilter((x: &Int) => { tryCalls = tryCalls + 1; *x == 2 }).unwrap()
    let f = xs.tryCloneWith((x: &Int) => { tryCalls = tryCalls + 1; *x }).unwrap()
    print("${d[0]} ${e.len()} ${e[0]} ${f[2]} ${tryCalls}")
    let empty = Array.tryEmpty[Int]().unwrap()
    let mut never = 0
    let g = empty.map((x: &Int) => { never = never + 1; *x })
    let h = empty.filter((x: &Int) => { never = never + 1; *x > 0 })
    print("${g.len()} ${h.len()} ${never}")
    let r = Res { k: 4 }
    let moved = xs.map(move (x: &Int) => r.k + x)
    print("${moved[0]} ${moved[2]}")
    let mut rs = Array.of(Res { k: 2 }, Res { k: 1 }, Res { k: 3 })
    rs.sortBy((a: &Res, b: &Res) => a.k.compareTo(b.k))
    print("${rs[0].k} ${rs[1].k} ${rs[2].k}")
}
`

const stdCallbacksAndSortOutput = "2 4 6 3\n2 3\n2 4 6 3\n2 1 2 3 9\n0 0 0\ndrop 4\n5 7\n1 2 3\ndrop 3\ndrop 2\ndrop 1\n"

func TestStdMethodConveniencesVM(t *testing.T) {
	t.Parallel()
	if got := runGeneratedVM(t, stdConvenienceSource, 30*time.Second); got != stdConvenienceOutput {
		t.Fatalf("stdout %q, want %q", got, stdConvenienceOutput)
	}
}

func TestStdMethodConveniencesNative(t *testing.T) {
	t.Parallel()
	if got := runGeneratedAOT(t, stdConvenienceSource, 10*time.Second); got != stdConvenienceOutput {
		t.Fatalf("stdout %q, want %q", got, stdConvenienceOutput)
	}
}

func TestConcreteReceiverMethodsVM(t *testing.T) {
	t.Parallel()
	if got := runGeneratedVM(t, stdConcreteReceiverSource, 30*time.Second); got != stdConcreteReceiverOutput {
		t.Fatalf("stdout %q, want %q", got, stdConcreteReceiverOutput)
	}
}

func TestConcreteReceiverMethodsNative(t *testing.T) {
	t.Parallel()
	if got := runGeneratedAOT(t, stdConcreteReceiverSource, 10*time.Second); got != stdConcreteReceiverOutput {
		t.Fatalf("stdout %q, want %q", got, stdConcreteReceiverOutput)
	}
}

func TestArrayCallbacksAndSortVM(t *testing.T) {
	t.Parallel()
	if got := runGeneratedVM(t, stdCallbacksAndSortSource, 30*time.Second); got != stdCallbacksAndSortOutput {
		t.Fatalf("stdout %q, want %q", got, stdCallbacksAndSortOutput)
	}
}

func TestArrayCallbacksAndSortNative(t *testing.T) {
	t.Parallel()
	if got := runGeneratedAOT(t, stdCallbacksAndSortSource, 10*time.Second); got != stdCallbacksAndSortOutput {
		t.Fatalf("stdout %q, want %q", got, stdCallbacksAndSortOutput)
	}
}

const sortPanicSource = `import task from std/task

type Res = resource { pub k Int }

fn Res.drop(move self) {
    print("drop ${self.k}")
}

fn sortBoom() -> Int {
    let mut xs = Array.of(Res { k: 1 }, Res { k: 2 }, Res { k: 3 })
    xs.sortBy((a: &Res, b: &Res) => {
        let _: Ordering = None.expect("sort boom")
        Ordering.Equal
    })
    0
}

async fn boom() -> Int {
    sortBoom()
}

async fn root() -> Int {
    await task.spawn(boom())
}

let ex = task.currentThreadExecutor()
print("${ex.runToCompletion(root())}")
`

func TestSortComparatorPanicPreservesOrderAndDropsOnceVM(t *testing.T) {
	t.Parallel()
	code, out, errOut := runGeneratedCodeVM(t, sortPanicSource)
	if code != 2 || out != "drop 3\ndrop 2\ndrop 1\n" || !strings.HasSuffix(errOut, "panic: sort boom\n") {
		t.Fatalf("vm: exit %d stdout %q stderr %q", code, out, errOut)
	}
}

func TestSortComparatorPanicPreservesOrderAndDropsOnceNative(t *testing.T) {
	t.Parallel()
	if testCompiler().CCompiler() == nil {
		t.Skip("needs a C compiler")
	}
	code, out, errOut := runGeneratedCodeNative(t, sortPanicSource)
	if code != 2 || out != "drop 3\ndrop 2\ndrop 1\n" || !strings.HasSuffix(errOut, "panic: sort boom\n") {
		t.Fatalf("native: exit %d stdout %q stderr %q", code, out, errOut)
	}
}

func runGeneratedCodeVM(t *testing.T, src string) (int, string, string) {
	t.Helper()
	m := generatedModule(t, src)
	var out, errOut bytes.Buffer
	code, err := driver.RunWith(m, driver.RunOptions{Cwd: t.TempDir()}, &out, &errOut, []string{"main/main.kg"})
	if err != nil {
		t.Fatalf("vm: %v", err)
	}
	return code, out.String(), errOut.String()
}

func runGeneratedCodeNative(t *testing.T, src string) (int, string, string) {
	t.Helper()
	m := generatedModule(t, src)
	exe := t.TempDir() + "/prog"
	var buildErr bytes.Buffer
	if ok, err := testBuild(m, exe, &buildErr); err != nil || !ok {
		t.Fatalf("build: %v\n%s", err, buildErr.String())
	}
	cmd := exec.Command(exe)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	return exitCodeOf(cmd.Run()), out.String(), errOut.String()
}
