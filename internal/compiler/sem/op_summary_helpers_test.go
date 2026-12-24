package sem_test

import (
	"kigumi/internal/compiler/sem"
)

func opFacts(r *sem.Result, name string) (facts []string, unresolved bool) {
	j := r.OpSummaryOf(findFnIn(r, name))
	for _, f := range j.Facts {
		facts = append(facts, f.Fact)
	}
	return facts, j.Unresolved
}

func findFnIn(r *sem.Result, name string) sem.EntityID {
	for id := 1; id < len(r.Entities); id++ {
		if e := r.Entities[id]; e.Kind == sem.EntFn && e.Name == name && r.Packages[e.Pkg].Path != "std" && !r.Packages[e.Pkg].Std {
			return sem.EntityID(id)
		}
	}
	return 0
}

func has(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}
