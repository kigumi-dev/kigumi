package sem_test

import (
	"slices"
	"testing"

	"kigumi/internal/compiler/sem"
	"kigumi/internal/lang/universe"
	"kigumi/internal/toolchain/contract/schema"
)

// The universe list and the names the checker declares are the same set, both ways.
func TestUniverseNamesMatchDeclarations(t *testing.T) {
	t.Parallel()
	res := sem.CheckWith(&sem.Module{}, schema.GenerateDerive)
	names := universe.Names()
	for _, n := range names {
		if n != universe.Nil && res.EntityOfName(n) == 0 {
			t.Errorf("%s is listed in the universe but not declared", n)
		}
	}
	for id := range res.Entities {
		n := res.Entities[id].Name
		if n != "" && res.EntityOfName(n) == sem.EntityID(id) && !slices.Contains(names, n) {
			t.Errorf("%s is declared in the universe scope but missing from internal/lang/universe", n)
		}
	}
}
