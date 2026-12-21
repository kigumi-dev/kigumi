package sem_test

import (
	"testing"

	"kigumi/internal/compiler/printer"
	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/token"
)

func TestExplicitTypeArgSyntaxResolves(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, src string }{
		{"result suffix", "fn same[T](x: T) -> T { x }\nfn use(x: Int!) -> Int! { same[Int!](x) }\n"},
		{"array of result", "fn same[T](x: T) -> T { x }\nfn use(x: Array[Int!]) -> Array[Int!] { same[Array[Int!]](x) }\n"},
		{"fixed array of result", "fn same[T](x: T) -> T { x }\nfn use(x: [Int!; 2]) -> [Int!; 2] { same[[Int!; 2]](x) }\n"},
		{"tuple of result", "fn same[T](x: T) -> T { x }\nfn use(x: (Int!, Int)) -> (Int!, Int) { same[(Int!, Int)](x) }\n"},
		{"unsafe fn type", "fn accepts[T]() -> Bool { true }\nfn use() -> Bool { accepts[unsafe fn() -> Int]() }\n"},
		{"array empty result", "fn use() -> usize { Array.empty[Int!]().len() }\n"},
		{"array empty unsafe fn", "fn use() -> usize { Array.empty[unsafe fn() -> Int]().len() }\n"},
		{"option type arg", "fn same[T](x: T) -> T { x }\nfn use(x: Array[Int?]) -> Array[Int?] { same[Array[Int?]](x) }\n"},
		{"fixed array type arg", "fn same[T](x: T) -> T { x }\nfn use(x: [Int; 2]) -> [Int; 2] { same[[Int; 2]](x) }\n"},
		{"try index", "fn use(xs: &Array[Int], i: usize!) -> Int! { Ok(xs[i?]) }\n"},
		{"plain index", "fn use(xs: &Array[Int], i: usize) -> Int { xs[i] }\n"},
		{"unsafe block index", "fn use(xs: &Array[Int], i: usize) -> Int { xs[unsafe { i }] }\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if res := checkArgon(t, tc.src); res.HasErrors() {
				t.Fatalf("check failed:\n%s", res.Render())
			}
		})
	}
}

func TestFormatPreservesExplicitTypeArgs(t *testing.T) {
	const src = "fn same[T](x: T) -> T {\n    x\n}\nfn use(x: Int!) -> Int! {\n    same[Int!](x)\n}\nfn useArray(x: Array[Int!]) -> Array[Int!] {\n    same[Array[Int!]](x)\n}\nfn useTuple(x: (Int!, Int)) -> (Int!, Int) {\n    same[(Int!, Int)](x)\n}\nfn useFixed(x: [Int!; 2]) -> [Int!; 2] {\n    same[[Int!; 2]](x)\n}\n"
	tree := syntax.Parse(token.NewFile("main/main.kg", []byte(src)))
	if tree.HasErrors() {
		t.Fatalf("parse errors:\n%s", tree.Dump())
	}
	out := printer.Print(tree)
	reparsed := syntax.Parse(token.NewFile("main/main.kg", []byte(out)))
	if reparsed.HasErrors() {
		t.Fatalf("formatted output does not parse:\n%s", out)
	}
	if twice := printer.Print(reparsed); twice != out {
		t.Fatalf("format is not idempotent:\n--- once ---\n%s--- twice ---\n%s", out, twice)
	}
	if res := checkArgon(t, out); res.HasErrors() {
		t.Fatalf("formatted output does not check:\n%s\n%s", out, res.Render())
	}
}
