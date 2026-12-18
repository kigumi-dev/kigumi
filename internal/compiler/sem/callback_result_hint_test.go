package sem_test

import (
	"strings"
	"testing"
)

func TestCallbackResultHints(t *testing.T) {
	for _, kind := range []string{"Fn", "FnMut", "FnOnce"} {
		t.Run(kind, func(t *testing.T) {
			src := "fn invoke[R, F: " + kind + "[fn() -> R]](mut f: F) -> R { f() }\n" + `
fn value() -> Result[Int, Void] { Ok(1) }
fn measure() -> Result[Int, Void] {
    invoke(() => {
        let n = value()?
        if n < 0 { fail () }
        Ok(n)
    })
}
fn main() {
    let result: Result[Int, Void] = invoke(() => { let n = value()?; Ok(n) })
    let _ = result
    let _ = measure()
}
`
			out := checkBlocking(t, "", src).Render()
			if strings.Contains(out, "error[") {
				t.Fatal(out)
			}
		})
	}
}

func TestCallbackResultHintsRejectWrongReturns(t *testing.T) {
	for _, tc := range []struct{ name, result, body, code string }{
		{"void", "Void", "let _ = value()?", "E712"},
		{"wrong_error", "Result[Int, Bool]", "let n = value()?; Ok(n)", "E713"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "fn invoke[R, F: FnOnce[fn() -> R]](f: F) -> R { f() }\nfn value() -> Result[Int, Void] { Ok(1) }\nfn measure() -> " + tc.result + " { invoke[" + tc.result + "](() => { " + tc.body + " }) }\n"
			out := checkBlocking(t, "", src).Render()
			if !strings.Contains(out, "error["+tc.code+"]") {
				t.Fatalf("want %s:\n%s", tc.code, out)
			}
		})
	}
}
