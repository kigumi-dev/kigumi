package plan_test

import (
	"testing"

	"kigumi/internal/compiler/mir"
)

const specComptimeConstSrc = `fn table[const N: usize]() -> usize { comptime { N * 2 } }
fn main() { print "${table[8]()} ${table[3]()}" }
`

// A comptime block that reads a const generic parameter folds per
// instantiation: each call's copy carries the value its argument fixed.
func TestSpecializeFoldsConstComptimePerInstance(t *testing.T) {
	t.Parallel()
	p := specialized(t, specComptimeConstSrc)
	if len(p.Diags) != 0 {
		t.Fatalf("diagnostics: %+v", p.Diags)
	}
	got := map[string]*mir.ComptimeFunc{}
	for _, cf := range p.Comptime {
		if cf.Cloned {
			got[cf.Owner.Name] = cf
		}
	}
	for name, want := range map[string]int64{"main.table[8]": 8, "main.table[3]": 3} {
		cf := got[name]
		if cf == nil {
			t.Fatalf("no comptime copy for %s among %d blocks", name, len(p.Comptime))
		}
		if !cf.Foldable() || len(cf.Args) != 1 || cf.Args[0].Int == nil || cf.Args[0].Int.Int64() != want {
			t.Fatalf("%s folds %+v, want %d", name, cf.Args, want)
		}
	}
	for _, cf := range p.Comptime {
		if cf.Owner.Name == "main.table" && cf.Foldable() {
			t.Fatalf("the uninstantiated generic body must not fold: %+v", cf.Args)
		}
	}
}
