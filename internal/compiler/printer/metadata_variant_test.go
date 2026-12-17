package printer_test

import (
	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/token"
	"strings"
	"testing"
)

func TestVariantMetadataFormatting(t *testing.T) {
	for _, src := range []string{
		"type T = A { meta.tag(\"a\") } | B(Int) { meta.tag(\"b\") }\n",
		"type T =\n A { meta.tag(\"a\") }\n | B(name: Int) { meta.tag(\"b\") }\n",
		"type T = | A { meta.tag(\"a\") }\n",
		"type T = | A( // payload\n Int\n) { // open\n // before\n meta.tag(\"a\") // after\n // end\n}\n",
	} {
		out := format(src)
		tree := syntax.Parse(token.NewFile("formatted.kg", []byte(out)))
		if tree.HasErrors() {
			t.Fatalf("format must parse:\n%s\n%s", out, tree.Dump())
		}
		if !strings.Contains(out, `meta.tag("a")`) {
			t.Fatalf("metadata lost:\n%s", out)
		}
		for _, marker := range []string{"// payload", "// open", "// before", "// after", "// end"} {
			if strings.Contains(src, marker) && strings.Count(out, marker) != 1 {
				t.Fatalf("comment lost or duplicated: %s\n%s", marker, out)
			}
		}
		if twice := format(out); out != twice {
			t.Fatalf("not idempotent:\n%s\n%s", out, twice)
		}
	}
}
