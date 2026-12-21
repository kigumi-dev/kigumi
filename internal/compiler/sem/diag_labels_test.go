package sem_test

import (
	"encoding/json"
	"strings"
	"testing"

	"kigumi/internal/lang/diag"
)

func TestSemDiagnosticsHaveNoPrivateLabels(t *testing.T) {
	t.Parallel()
	for _, src := range []string{
		"fn nil() {}\n",
		"pub(in app.other) fn wrong() -> Int { 1 }\n",
		"async noalloc fn task() {}\n",
	} {
		res := checkArgon(t, src)
		if !res.HasErrors() {
			t.Fatalf("expected an error for %q", src)
		}
		raw, err := json.Marshal(diag.Report(res, res.DiagnosticsAll()))
		if err != nil {
			t.Fatal(err)
		}
		out := string(raw)
		for _, bad := range []string{"v2.", " B2)", " B3)", " B4)", " C1)"} {
			if strings.Contains(out, bad) {
				t.Fatalf("diagnostic JSON leaks %q for %q: %s", bad, src, out)
			}
		}
	}
}
