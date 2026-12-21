package schema_test

import (
	"fmt"
	"strings"
	"testing"

	"kigumi/internal/toolchain/contract/schema"
)

func TestEmitCHeaderNestedCallbacks(t *testing.T) {
	m, res := loadModule(t, `
extern(C) {
    fn outer(cb: extern(C) fn() -> extern(C) fn(i32) -> i32) -> Void
    fn arrays(cb: extern(C) fn() -> *mut [u8; 4]) -> Void
}
`)
	mod, _ := schema.Build(m, res, schema.Options{})
	h := schema.EmitCHeader(mod, schema.CHeaderOptions{})
	if len(h.Diagnostics) != 0 {
		t.Fatalf("diagnostics: %+v", h.Diagnostics)
	}
	for _, want := range []string{
		"void outer(int32_t (*(*cb)(void))(int32_t arg0));",
		"void arrays(uint8_t (*(*cb)(void))[4]);",
	} {
		if !strings.Contains(h.Text, want) {
			t.Errorf("missing %q in:\n%s", want, h.Text)
		}
	}
}

func TestEmitCHeaderCompatibleSymbolsMerge(t *testing.T) {
	m, res := loadModule(t, `
extern(C) {
    @linkName("shared")
    fn one(a: i32) -> i32
    @linkName("shared")
    fn two(value: i32) -> i32
}
`)
	mod, _ := schema.Build(m, res, schema.Options{})
	h := schema.EmitCHeader(mod, schema.CHeaderOptions{})
	if len(h.Diagnostics) != 0 {
		t.Fatalf("diagnostics: %+v", h.Diagnostics)
	}
	if n := strings.Count(h.Text, "shared("); n != 1 {
		t.Errorf("compatible prototypes emitted %d times:\n%s", n, h.Text)
	}
}

func TestEmitCHeaderIncompatibleSymbolStillDiagnosed(t *testing.T) {
	prim := func(name string) *schema.TypeRef {
		return &schema.TypeRef{Kind: schema.TRPrim, Display: name, Prim: name}
	}
	fn := func(id, name string, arity int) *schema.Declaration {
		d := &schema.Declaration{
			ID:     id,
			Kind:   schema.KindFn,
			Name:   name,
			ABI:    &schema.ABI{Block: "extern", Name: "C", Symbol: "dup"},
			Return: prim("i32"),
		}
		for i := range arity {
			d.Params = append(d.Params, &schema.Member{ID: fmt.Sprintf("%s.p%d", id, i), Name: fmt.Sprintf("p%d", i), Type: prim("i32")})
		}
		return d
	}
	mod := &schema.Module{Declarations: []*schema.Declaration{
		fn("m#fn:a", "a", 1),
		fn("m#fn:b", "b", 2),
	}}
	h := schema.EmitCHeader(mod, schema.CHeaderOptions{})
	if len(h.Diagnostics) != 1 || h.Diagnostics[0].Code != schema.DiagCHeaderDuplicateName {
		t.Fatalf("incompatible declarations must still warn: %+v", h.Diagnostics)
	}
}

func TestEmitCHeaderCXXKeywordsInFieldsAndParams(t *testing.T) {
	m, res := loadModule(t, `
pub type Item layout(C) = {
    pub class i32
}
extern(C) {
    fn take(class: i32, value: i32) -> Void
}
`)
	mod, _ := schema.Build(m, res, schema.Options{})
	h := schema.EmitCHeader(mod, schema.CHeaderOptions{})
	if len(h.Diagnostics) != 0 {
		t.Fatalf("diagnostics: %+v", h.Diagnostics)
	}
	for _, want := range []string{"int32_t f0;", "void take(int32_t arg0, int32_t value);"} {
		if !strings.Contains(h.Text, want) {
			t.Errorf("missing %q in:\n%s", want, h.Text)
		}
	}
	if strings.Contains(h.Text, "class") {
		t.Errorf("C++ keyword leaked into header:\n%s", h.Text)
	}
}
