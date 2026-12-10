package schema_test

import (
	"strings"
	"testing"

	"kigumi/internal/toolchain/contract/schema"
)

// A `[T; N]` field keeps the fixedArray shape in the IR and is spelled in brackets wherever text shows it.
func TestArrayTypeDisplayUsesBrackets(t *testing.T) {
	m, res := loadModule(t, `pub type Packet layout(C) = {
    pub tag u8
    pub body [u8; 4]
}

pub type Grid = {
    pub rows [[u16; 2]; 3]
}
`)
	mod, _ := schema.Build(m, res, schema.Options{})
	var body, rows *schema.TypeRef
	for _, d := range mod.Declarations {
		for _, f := range d.Fields {
			switch f.Name {
			case "body":
				body = f.Type
			case "rows":
				rows = f.Type
			}
		}
	}
	if body == nil || body.Display != "[u8; 4]" || body.WellKnown != schema.WKFixedArray || len(body.Args) != 2 || body.Args[1].Value != "4" {
		t.Fatalf("body: %+v", body)
	}
	if rows == nil || rows.Display != "[[u16; 2]; 3]" || rows.Args[0].Display != "[u16; 2]" {
		t.Fatalf("rows: %+v", rows)
	}
	h := schema.EmitCHeader(mod, schema.CHeaderOptions{})
	for _, want := range []string{"uint8_t body[4];"} {
		if !strings.Contains(h.Text, want) {
			t.Errorf("header lacks %q:\n%s", want, h.Text)
		}
	}
	if strings.Contains(h.Text, "FixedArray") {
		t.Errorf("header spells the retired name:\n%s", h.Text)
	}
}
