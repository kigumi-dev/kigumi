package syntax_test

import (
	"encoding/json"
	"strings"
	"testing"

	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/diag"
	"kigumi/internal/lang/token"
)

func TestParserDiagnosticsHaveNoPrivateLabels(t *testing.T) {
	t.Parallel()
	for _, src := range []string{
		"let x: String? = nil\n",
		"match x {\n    nil -> 0\n}\n",
		"pub(self) fn same() {}\n",
		"pure noalloc {\n    fn hash(self) -> u64 { 0 }\n}\n",
		"let g = a && b || c\n",
	} {
		tree := syntax.Parse(token.NewFile("x.kg", []byte(src)))
		if len(tree.Diags) == 0 {
			t.Fatalf("expected a diagnostic for %q", src)
		}
		raw, err := json.Marshal(diag.Report(nil, tree.Diags))
		if err != nil {
			t.Fatal(err)
		}
		out := string(raw)
		for _, bad := range []string{"v2.", " B2)", " B3)", " B4)", " C1)"} {
			if strings.Contains(out, bad) {
				t.Fatalf("diagnostic JSON leaks %q: %s", bad, out)
			}
		}
	}
}
