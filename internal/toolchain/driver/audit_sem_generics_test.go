package driver_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"kigumi/internal/toolchain/driver"
)

const auditSemGenericsSrc = `import task from std/task

interface Convert[T] {
    fn convert(self) -> T
}

type Item = { pub n Int }

fn Item.convert(self) -> Int { self.n }

interface IntGo {
    fn go(self, value: Item) -> Int
}

type Bridge = {}

fn Bridge.go[T, U: Convert[T]](self, value: U) -> T { value.convert() }

fn useGo[B: IntGo](b: B) -> Int { b.go(Item { n: 7 }) }

interface Valued {
    fn value(self) -> Int
}

type ValuedAlias = alias Valued

type Valuer = { pub n Int }

fn Valuer.value(self) -> Int { self.n }

fn readValued[T: ValuedAlias](x: T) -> Int { x.value() }

type AliasPair[A, B] = { pub a A, pub b B }

type Rev[X, Y] = alias AliasPair[Y, X]

type StrIntPair = alias AliasPair[String, Int]

fn readPair(p: AliasPair[String, Int]) -> Int {
    let StrIntPair { b } = p
    b
}

interface Show {
    fn show(self) -> String
}

interface I {
    fn f[T: Show](self, x: T) -> String
}

@impl(I)
type P = { pub n Int }

fn P.show(self) -> String { "${self.n}" }

fn P.f[U: Show](self, x: U) -> String { x.show() }

fn useReq[X: I](x: X) -> String { x.f(P { n: 9 }) }

interface ConstI[const N: usize] {
    fn get(self) -> [Int; N]
}

@impl(ConstI[3])
type CP = { pub n Int }

fn CP.get(self) -> [Int; 3] { [0; 3] }

interface NegI[const N: i8] {
    fn get(self) -> i8
}

@impl(NegI[-3])
type NP = {}

fn NP.get(self) -> i8 { -3 }

type ConstV[const N: i8] = { pub n i8 }

fn negV(v: ConstV[-3]) -> i8 { v.n }

fn optional(r: &u8) -> Option[[u8; 1]] { [r] }

fn result(r: &u8) -> Result[[u8; 1], String] { [r] }

type Holder = { pub pool task.BlockingPool }

fn ignored(pool: task.BlockingPool, n: Int = 0) -> Int { n }

fn ignoredHolder(h: Holder, n: Int = 0) -> Int { n }

fn take(pool: task.BlockingPool, n: Int) -> Int { n }

fn copy[T: Copy](x: T) -> T { x }

fn main() -> Void {
    print "${useGo(Bridge {})}"
    print useReq(P { n: 9 })
    print "${readValued(Valuer { n: 11 })}"
    let pair = Rev[Int, String] { a: "rev", b: 4 }
    print "${pair.a} ${pair.b} ${readPair(AliasPair { a: "x", b: 6 })}"
    let cp: ConstI[3] = CP { n: 1 }
    print "${cp.get()[0]}"
    let npi: NegI[-3] = NP {}
    let nv: ConstV[-3] = ConstV[-3] { n: -7 }
    print "${npi.get()} ${negV(nv)}"
    let x: u8 = 7
    let a = match optional(&x) {
        Some(v) -> v[0]
        None -> 0
    }
    let b = match result(&x) {
        Ok(v) -> v[0]
        Err(_) -> 0
    }
    print "${a} ${b}"
    let pool = task.BlockingPool.new(1)
    let h = Holder { pool: pool }
    _ = copy(pool)
    _ = copy(pool)
    _ = copy(h)
    print "${take(pool, 0)} ${take(pool, 0)} ${ignoredHolder(h, 0)} ${ignored(pool)}"
}
`

const auditSemGenericsOut = `7
9
11
rev 4 6
0
-3 -7
7 7
0 0 0 0
`

func auditSemGenericsModule(t *testing.T) (*driver.Module, string) {
	t.Helper()
	std, _ := filepath.Abs("../../../std")
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "mod.kg"), []byte("Module {\n    name: \"auditsemgen\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n"), 0o644)
	os.WriteFile(filepath.Join(root, "main.kg"), []byte(auditSemGenericsSrc), 0o644)
	m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std})
	if err != nil {
		t.Fatal(err)
	}
	return m, root
}

func TestAuditSemGenericsVM(t *testing.T) {
	t.Parallel()
	m, root := auditSemGenericsModule(t)
	var out, errOut bytes.Buffer
	code, err := driver.RunWith(m, driver.RunOptions{Cwd: root}, &out, &errOut, []string{"main.kg"})
	if err != nil || code != 0 {
		t.Fatalf("run: code %d, %v\n%s", code, err, errOut.String())
	}
	if out.String() != auditSemGenericsOut {
		t.Errorf("stdout\n%s\nwant\n%s", out.String(), auditSemGenericsOut)
	}
}

func TestAuditSemGenericsNative(t *testing.T) {
	t.Parallel()
	if testCompiler().CCompiler() == nil {
		t.Skip("no C compiler")
	}
	m, root := auditSemGenericsModule(t)
	exe := filepath.Join(root, "prog")
	var buildErr bytes.Buffer
	if ok, err := driver.BuildWith(m, exe, &buildErr, driver.BuildOptions{}); err != nil || !ok {
		t.Fatalf("build: %v\n%s", err, buildErr.String())
	}
	got, err := exec.Command(exe).CombinedOutput()
	if err != nil {
		t.Fatalf("run: %v\n%s", err, got)
	}
	if string(got) != auditSemGenericsOut {
		t.Errorf("stdout\n%s\nwant\n%s", got, auditSemGenericsOut)
	}
}
