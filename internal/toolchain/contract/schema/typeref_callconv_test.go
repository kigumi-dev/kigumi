package schema_test

import (
	"encoding/json"
	"strings"
	"testing"

	"kigumi/internal/toolchain/contract/schema"
)

func TestBuildTypeRefCallingConvention(t *testing.T) {
	m, res := loadModule(t, `
pub fn calls(plain: fn(i32) -> i32, c: extern(C) fn(i32) -> i32, cv: extern(C) fn(...) -> Void) {}
`)
	mod, _ := schema.Build(m, res, schema.Options{})
	var calls *schema.Declaration
	for _, d := range mod.Declarations {
		if d.Name == "calls" {
			calls = d
		}
	}
	if calls == nil || len(calls.Params) != 3 {
		t.Fatalf("unexpected declaration: %+v", calls)
	}
	plain, c, cv := calls.Params[0].Type, calls.Params[1].Type, calls.Params[2].Type
	if plain.CallingConvention != schema.CallConvKigumi || plain.Variadic {
		t.Errorf("plain callback = %+v", plain)
	}
	if c.CallingConvention != schema.CallConvC || c.Variadic {
		t.Errorf("C callback = %+v", c)
	}
	if cv.CallingConvention != schema.CallConvC || !cv.Variadic {
		t.Errorf("C variadic callback = %+v", cv)
	}
	encoded, err := json.Marshal(calls.Params)
	if err != nil {
		t.Fatal(err)
	}
	text := string(encoded)
	if strings.Count(text, `"callingConvention":"kigumi"`) != 1 ||
		strings.Count(text, `"callingConvention":"c"`) != 2 {
		t.Fatalf("calling conventions missing from JSON: %s", encoded)
	}
}
