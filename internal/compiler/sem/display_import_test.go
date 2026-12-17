package sem_test

import (
	"strings"
	"testing"
)

func TestDerivedDisplaySelectedImportIsUsed(t *testing.T) {
	t.Parallel()
	for _, imp := range []string{"import {Display} from std/fmt", "import {Display as Show} from std/fmt"} {
		res := checkArgon(t, imp+"\ntype R = { pub value Int }\nfn f(r: R) -> String { r.display() }")
		if res.HasErrors() || strings.Contains(res.Render(), "W100") {
			t.Fatalf("derived display did not use import:\n%s", res.Render())
		}
	}
}
