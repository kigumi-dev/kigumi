package verify_test

import (
	"testing"

	midir "kigumi/internal/compiler/mir/ir"

	"kigumi/internal/compiler/sem"
	"kigumi/internal/devkit/mirfixture"
)

func TestVerifyConstantKindFitsType(t *testing.T) {
	t.Parallel()
	p := mirfixture.Built(t, `fn one() -> Int { 1 }`)
	f := mirfixture.FuncNamed(t, p, "main.one")
	nth(t, f, midir.OpConst, 0).Lit.Kind = sem.LitBytes
	mirfixture.WantRule(t, p, "types", "constant kind")
}
