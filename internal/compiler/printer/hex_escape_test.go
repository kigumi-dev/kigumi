package printer_test

import (
	"testing"

	"kigumi/internal/compiler/printer"
	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/token"
)

func TestHexEscapeFormatting(t *testing.T) {
	for _, src := range []string{
		`let s = "\x00\x1b[0m\x7F"` + "\n",
		`let c = '\x27'` + "\n",
		`let s = "${'\x7d'} \x24{value}"` + "\n",
		`let b = b"\x80\xff"` + "\n",
		`let p = $"echo \x22a\x20b\x22"` + "\n",
	} {
		t.Run(src, func(t *testing.T) {
			tree := syntax.Parse(token.NewFile("hex.kg", []byte(src)))
			if tree.HasErrors() {
				t.Fatalf("input did not parse: %v", tree.Diags)
			}
			once := printer.Print(tree)
			if once != src {
				t.Fatalf("formatter changed the escape spelling:\n%s\nwant:\n%s", once, src)
			}
			reparsed := syntax.Parse(token.NewFile("formatted.kg", []byte(once)))
			if reparsed.HasErrors() {
				t.Fatalf("formatted source did not parse: %v", reparsed.Diags)
			}
			if twice := printer.Print(reparsed); twice != once {
				t.Fatalf("formatting is not idempotent:\n%s", twice)
			}
		})
	}
}
