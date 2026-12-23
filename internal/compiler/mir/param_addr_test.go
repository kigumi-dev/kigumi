package mir_test

import (
	"testing"

	"kigumi/internal/devkit/mirfixture"
)

const paramAddrSrc = `
type Pt = {
    pub mut x Int
    pub mut y Int
}

type Wrap = {
    pub mut a [Pt; 3]
}

fn written(mut w: Wrap) -> Int {
    w.a[0].x = 1
    w.a[0].x
}

fn borrowed(mut w: Wrap) -> Int {
    let r = &mut w
    r.a[1].y = 2
    w.a[1].y
}

fn read(w: Wrap) -> Int {
    w.a[0].x + w.a[1].y
}

fn main() -> Void! {}
`

func TestReadOnlyParamSeesAWriteThroughAnAddress(t *testing.T) {
	p := mirfixture.Planned(t, paramAddrSrc)
	for name, want := range map[string]bool{"main.written": false, "main.borrowed": false, "main.read": true} {
		g := mirfixture.FuncNamed(t, p, name)
		if got := p.ReadOnlyParam(g, 0); got != want {
			t.Errorf("%s: read-only parameter = %v, want %v:\n%s", name, got, want, p.Dump())
		}
	}
}
