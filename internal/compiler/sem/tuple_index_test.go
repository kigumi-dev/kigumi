package sem_test

import (
	"strings"
	"testing"
)

func TestTupleNumericProjectionSemantics(t *testing.T) {
	t.Parallel()
	const src = `
type Point = { _0 Int, _1 Int }

fn pair() -> (Int, (Int, Int)) {
    (1, (2, 3))
}

fn pairOpt() -> Option[(Int, (Int, Int))] {
    Some((4, (5, 6)))
}

fn id(x: Int) -> Int { x }

fn projections(p: (Int, (Int, Int)), o: Option[(Int, (Int, Int))], rec: Point) -> Int {
    let a = p.0
    let b = p.0
    let c = p.1.0
    let d = p.1.1
    let e = o?.0 || 0
    let f = o?.1.1 || 0
    let g = rec._0
    let m = (10, 20)
    a + b + c + d + e + f + g + m.0 + m.1
}

fn callable() -> Int {
    let t = (id, 4)
    t.0(1) + t.1
}

fn indexed() -> Int {
    let t = ([10, 20], 3)
    t.0[1] + t.1
}

fn nestedOption() -> Int {
    let o = Some(((1, 2), 3))
    o?.0.1 || 0
}

fn partialMove() -> String {
    let p = ("a", "b")
    let s = move p.0
    let rest = p.1
    s + rest
}
`
	if out := checkArgon(t, src).Render(); out != "" {
		t.Fatalf("tuple projections should check cleanly:\n%s", out)
	}
}

func TestTupleNumericProjectionDiagnostics(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, src, want string
	}{
		{
			name: "out_of_range",
			src:  `fn f(p: (Int, Int)) -> Int { p.2 }`,
			want: "E977",
		},
		{
			name: "huge_index",
			src:  `fn f(p: (Int, Int)) -> Int { p.999999999999999999999999999999999999 }`,
			want: "E977",
		},
		{
			name: "record_numeric",
			src:  "type P = { _0 Int }\nfn f(p: P) -> Int { p.0 }",
			want: "E978",
		},
		{
			name: "int_numeric",
			src:  `fn f(x: Int) -> Int { x.0 }`,
			want: "E978",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := checkArgon(t, tc.src).Render()
			if !strings.Contains(out, tc.want) {
				t.Fatalf("expected %s, got:\n%s", tc.want, out)
			}
		})
	}
	out := checkArgon(t, "type P = { _0 Int }\nfn f(p: P) -> Int { p.0 }").Render()
	if !strings.Contains(out, "._0") {
		t.Fatalf("record numeric rejection should point at `._0`:\n%s", out)
	}
}

func TestTupleUnderscoreProjectionRejected(t *testing.T) {
	t.Parallel()
	out := checkArgon(t, "fn f(p: (Int, Int)) -> Int { p._0 }").Render()
	if out == "" {
		t.Fatal("`p._0` on a tuple must be rejected")
	}
}

func TestTupleNumericProjectionKeepsFieldMutabilityRules(t *testing.T) {
	t.Parallel()
	assign := checkArgon(t, "fn f() {\n    let mut m = (1, 2)\n    m.0 = 3\n    m.1 = 4\n}\n").Render()
	if strings.Count(assign, "E702") != 2 {
		t.Fatalf("tuple field assignment must stay E702 for every index:\n%s", assign)
	}
	borrow := checkArgon(t, "fn f() {\n    let mut m = (1, 2)\n    let a = &mut m.0\n    let b = &mut m.1\n    _ = a\n    _ = b\n}\n").Render()
	if strings.Count(borrow, "E703") != 2 {
		t.Fatalf("tuple field `&mut` must stay E703 for every index:\n%s", borrow)
	}
}
