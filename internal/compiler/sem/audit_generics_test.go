package sem_test

import (
	"strings"
	"testing"
)

func requireCleanSem(t *testing.T, src string) {
	t.Helper()
	if res := checkArgon(t, src); res.HasErrors() {
		t.Fatalf("unexpected diagnostics:\n%s", res.Render())
	}
}

func requireSemCode(t *testing.T, src, code string) string {
	t.Helper()
	out := checkArgon(t, src).Render()
	if !strings.Contains(out, code) {
		t.Fatalf("expected %s, got:\n%s", code, out)
	}
	return out
}

func TestTransparentInterfaceAliasInConstraintAndImpl(t *testing.T) {
	t.Parallel()
	requireCleanSem(t, `
interface Valued {
    fn value(self) -> Int
}

type ValuedAlias = alias Valued

type Item = { pub n Int }

fn Item.value(self) -> Int { self.n }

fn read[T: ValuedAlias](x: T) -> Int { x.value() }

@impl(ValuedAlias)
type Wrapped = { pub n Int }

fn Wrapped.value(self) -> Int { self.n }
`)
	requireSemCode(t, `
type NotIface = alias Int
fn f[T: NotIface](x: T) {}
`, "E248")
	requireSemCode(t, `
type NotIface = alias Int
@impl(NotIface)
type X = { pub v Int }
`, "E211")
	requireSemCode(t, `
interface Valued { fn value(self) -> Int }
@impl(Valued)
type A = alias Int
`, "E213")
	requireSemCode(t, `
interface Valued { fn value(self) -> Int }
type ValuedAlias = alias Valued
@impl(ValuedAlias)
type X = { pub v Int }
`, "E304")
}

func TestRecordAliasPatterns(t *testing.T) {
	t.Parallel()
	requireCleanSem(t, `
type Pair = { pub x Int }

type PairAlias = alias Pair

fn take(p: Pair) -> Int {
    let PairAlias { x } = p
    x
}

type Generic[T] = { pub v T }

type IntBox = alias Generic[Int]

fn takeBox(b: Generic[Int]) -> Int {
    let IntBox { v } = b
    v
}
`)
	requireSemCode(t, `
type Pair = { pub x Int }
type PairAlias = alias Pair
fn take(p: Pair) -> Int {
    let PairAlias { y } = p
    y
}
`, "E807")
	requireSemCode(t, `
type Generic[T] = { pub v T }
type IntBox = alias Generic[Int]
fn take(b: Generic[String]) -> Int {
    let IntBox { v } = b
    v
}
`, "E810")
}

func TestGenericAliasRecordLiteral(t *testing.T) {
	t.Parallel()
	requireCleanSem(t, `
type Pair[A, B] = { pub a A, pub b B }

type Reverse[X, Y] = alias Pair[Y, X]

fn mk() -> Pair[String, Int] {
    let p = Reverse[Int, String] { a: "s", b: 7 }
    p
}

fn inferred() -> Pair[String, Int] {
    let p = Reverse { a: "s", b: 7 }
    p
}
`)
	requireSemCode(t, `
type Pair[A, B] = { pub a A, pub b B }
type Reverse[X, Y] = alias Pair[Y, X]
fn bad() -> Pair[String, Int] {
    Reverse[Int, String] { a: 7, b: 7 }
}
`, "E400")
}

func TestKnownTypeArgumentsSubstitutedIntoConstraints(t *testing.T) {
	t.Parallel()
	requireCleanSem(t, `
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

fn use[B: IntGo](b: B) -> Int { b.go(Item { n: 7 }) }

fn main() -> Void {
    print("${use(Bridge {})}")
}
`)
	requireSemCode(t, `
interface Convert[T] {
    fn convert(self) -> T
}

type Item = { pub n Int }

fn Item.convert(self) -> String { "bad" }

interface IntGo {
    fn go(self, value: Item) -> Int
}

type Bridge = {}

fn Bridge.go[T, U: Convert[T]](self, value: U) -> T { value.convert() }

fn use[B: IntGo](b: B) -> Int { b.go(Item { n: 7 }) }

fn main() -> Void {
    print("${use(Bridge {})}")
}
`, "E300")
}

func TestGenericRequirementExistingConstraintConformance(t *testing.T) {
	t.Parallel()
	requireCleanSem(t, `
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

fn use[X: I](x: X) -> String { x.f(P { n: 1 }) }
`)
	requireSemCode(t, `
interface Show {
    fn show(self) -> String
}

interface I {
    fn f[T](self, x: T) -> String
}

@impl(I)
type P = { pub n Int }

fn P.f[U: Show](self, x: U) -> String { x.show() }
`, "E304")
}

func TestImplConstArgumentsUseInterfaceParams(t *testing.T) {
	t.Parallel()
	const src = `
interface I[const N: usize] {
    fn get(self) -> [Int; N]
}

@impl(I[3])
type P = { pub n Int }

fn P.get(self) -> [Int; 3] { [0; 3] }

const K: usize = 3

@impl(I[K])
type Q = { pub n Int }

fn Q.get(self) -> [Int; K] { [0; K] }
`
	requireCleanSem(t, src)
	requireSemCode(t, `
interface I[const N: usize] {
    fn get(self) -> [Int; N]
}

@impl(I[2])
type P = { pub n Int }

fn P.get(self) -> [Int; 3] { [0; 3] }
`, "E304")
	out := requireSemCode(t, `
interface I[const N: usize] {
    fn get(self) -> [Int; N]
}

@impl(I[String])
type P = { pub n Int }

fn P.get(self) -> [Int; 3] { [0; 3] }
`, "E1006")
	if strings.Contains(out, "panic") {
		t.Fatalf("const slot type name panicked:\n%s", out)
	}
}

func TestNegativeConstArgumentsInTypePosition(t *testing.T) {
	t.Parallel()
	requireCleanSem(t, `
interface I[const N: i8] {
    fn get(self) -> Int
}

type V[const N: i8] = { pub n Int }

fn asI8[const N: i8]() -> i8 { N }

fn use[T: I[-3]](x: T) -> Int { x.get() }

fn take(v: V[-3]) -> Int { v.n }

fn call() -> i8 { asI8[-3]() }

const NEG: i8 = -3

fn named() -> Int {
    let v: V[NEG] = V[NEG] { n: 1 }
    v.n
}
`)
	requireSemCode(t, `
interface I[const N: i8] {
    fn get(self) -> Int
}

fn bad[T: I[-129]](x: T) {}
`, "E402")
	requireSemCode(t, `
type V[const N: i8] = { pub n Int }

fn bad(v: V[-129]) {}
`, "E402")
}

func TestRequirementConstSlotRejectsTypeName(t *testing.T) {
	t.Parallel()
	requireCleanSem(t, `
interface I {
    fn f[const N: usize](self) -> [Int; N]
}

type X = { pub n Int }

fn X.f[const M: usize](self) -> [Int; M] { [0; M] }

fn use[T: I](x: T) {
    let a: [Int; 3] = x.f[3]()
    _ = a
}
`)
	out := requireSemCode(t, `
interface I {
    fn f[const N: usize](self) -> [Int; N]
}

fn use[T: I](x: T) {
    let a = x.f[Int]()
    _ = a
}
`, "E1006")
	if strings.Contains(out, "panic") || strings.Contains(out, "internal error") {
		t.Fatalf("invalid const argument caused an internal failure:\n%s", out)
	}
	requireSemCode(t, `
interface J {
    fn f[T, const N: usize](self) -> usize
}

fn use[T: J](x: T) {
    let a = x.f[Int, String]()
    _ = a
}
`, "E1006")
}

func TestDefaultArgumentDoesNotFreezeCopyProperties(t *testing.T) {
	t.Parallel()
	requireCleanSem(t, `
import task from std/task

type Holder = { pub pool task.BlockingPool }

fn ignored(pool: task.BlockingPool, n: Int = 0) -> Int { n }

fn ignoredHolder(h: Holder, n: Int = 0) -> Int { n }

fn take(pool: task.BlockingPool, n: Int) -> Int { n }

fn copy[T: Copy](x: T) -> T { x }

fn use() -> Int {
    let pool = task.BlockingPool.new(1)
    let h = Holder { pool: pool }
    _ = copy(pool)
    _ = copy(pool)
    _ = copy(h)
    take(pool, 0) + take(pool, 0) + ignoredHolder(h, 0)
}
`)
}

func TestWrappedFixedArrayExpectedElementType(t *testing.T) {
	t.Parallel()
	requireCleanSem(t, `
fn optional(r: &u8) -> Option[[u8; 1]] { [r] }

fn result(r: &u8) -> Result[[u8; 1], String] { [r] }
`)
	requireSemCode(t, `
fn bad(r: &u8) -> Option[[u8; 2]] { [r] }
`, "E400")
	requireSemCode(t, `
type Box = resource { pub mut v Int }

fn bad(r: &mut Box) -> Option[[Box; 1]] { [r] }
`, "E517")
	requireSemCode(t, `
fn bad(r: &u8) -> Option[[u8; 1]] { [&r] }
`, "E400")
}
