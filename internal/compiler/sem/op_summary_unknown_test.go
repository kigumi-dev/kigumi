package sem_test

import (
	"strings"
	"testing"

	"kigumi/internal/compiler/sem"
)

func TestOpSummaryExplainNamesTheUnverifiedCallee(t *testing.T) {
	t.Parallel()
	r := checkOp(t, `
import ffi from std/ffi

pub fn opens() {
    _ = ffi.errno()
}

let n = 1
`)
	any := false
	for f := sem.FactAlloc; f <= sem.FactSpawn; f++ {
		for _, hop := range r.ExplainOpFact(findFnIn(r, "opens"), f).Chain {
			if strings.Contains(hop.Text, "has no body or reviewed summary") {
				any = true
			}
		}
	}
	if !any {
		t.Fatal("an unknown fact must name the callee whose summary is unverified")
	}
}
