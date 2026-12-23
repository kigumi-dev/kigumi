package build_test

import (
	"testing"

	midir "kigumi/internal/compiler/mir/ir"
	"kigumi/internal/devkit/mirfixture"
)

const lateBaseSrc = `
type Pt = {pub mut x Int, pub mut y Int}
type W = {pub mut a [Pt; 2], pub mut n Int}

fn put(v: &mut [Pt; 2]) -> Int {
    v[0] = Pt { x: 9, y: 9 }
    3
}

fn inc(n: Int) -> Int { n + 1 }

fn writes(w: &mut W) { w.a[0].x = put(&mut w.a) }
fn reads(w: &mut W) { w.a[0].x = inc(w.n) }
fn main() -> Void! {}
`

func opsAround(f *midir.Func) (project, store, callAt int) {
	project, store, callAt = -1, -1, -1
	i := 0
	for _, blk := range f.Blocks {
		for _, in := range blk.Insts {
			switch in.Op {
			case midir.OpCall:
				if callAt < 0 && in.Ent != 0 {
					callAt = i
				}
			case midir.OpSetField:
				store = i
			case midir.OpIndex:
				project = i
			}
			i++
		}
	}
	return
}

func TestStoreTargetFollowsARightHandSideThatWritesItsRoot(t *testing.T) {
	p := mirfixture.Planned(t, lateBaseSrc)
	for name, early := range map[string]bool{"main.writes": false, "main.reads": true} {
		project, store, call := opsAround(mirfixture.FuncNamed(t, p, name))
		if project < 0 || store < 0 || call < 0 {
			t.Fatalf("%s: missing op (index %d, store %d, call %d):\n%s", name, project, store, call, p.Dump())
		}
		if (project < call) != early {
			t.Errorf("%s: index at %d, call at %d, store at %d:\n%s", name, project, call, store, p.Dump())
		}
	}
}
