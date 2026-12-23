package schema_test

import (
	"testing"

	"kigumi/internal/toolchain/contract/schema"
)

func TestDeclarationDisplayOmitsAttributes(t *testing.T) {
	m, res := loadModule(t, `extern(C) {
    @alloc(none)
    pub fn clock() -> i32
}
`)
	mod, _ := schema.Build(m, res, schema.Options{})
	for _, d := range mod.Declarations {
		if d.Name == "clock" && d.Display != "pub fn clock() -> i32" {
			t.Fatalf("display %q", d.Display)
		}
	}
}
