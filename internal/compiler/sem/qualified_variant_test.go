package sem_test

import (
	"strings"
	"testing"
)

func TestQualifiedVariantsKeepOrdinaryBindings(t *testing.T) {
	t.Parallel()
	library := `pub type Token[T] = None | Some(T) | Int(Int) | Zero
pub type Reader = { pub tag Int }
pub type View = alias fn() -> String
`
	source := `import {Token, Reader, View} from lib
type Event = Reader(Int) | Int(Int) | None
fn use() {
    let n: Int = 7
    let r = Reader { tag: n }
    let event = Event.Reader(r.tag)
    let token: Token[Int] = Token.Some(n)
    let empty: Token[Int] = Token.None
    let ordinary: Int? = Some(n)
    let missing: Int? = None
    let view: View = () => "n=${n}"
    _ = view()
    _ = event is Event.Reader(7)
    _ = token is Token.Some(7)
    _ = empty is Token.None
    _ = ordinary is Some(7)
    _ = missing is None
}
`
	if res := checkDiagnosticPackages(t, library, source); res.HasErrors() {
		t.Fatal(res.Render())
	}
}

func TestBarePreludeVariantDoesNotSelectLocalADT(t *testing.T) {
	t.Parallel()
	source := `type Space = None | Small
fn wrong() -> Space { None }
`
	out := checkArgon(t, source).Render()
	if !strings.Contains(out, "E400") || strings.Contains(out, "E255") {
		t.Fatalf("bare None must remain Option.None:\n%s", out)
	}
}
