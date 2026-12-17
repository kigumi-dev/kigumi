package schema_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"kigumi/internal/compiler/sem"
	"kigumi/internal/toolchain/contract/schema"
)

func TestMetadataValuesRoundTrip(t *testing.T) {
	m, res := loadModule(t, `@schema
pub type Mark = {}
pub pure fn integer(value: u128) -> Mark { Mark {} }
pub pure fn letter(value: Char) -> Mark { Mark {} }
pub pure fn text(value: String) -> Mark { Mark {} }
pub pure fn bytes(value: Bytes) -> Mark { Mark {} }
pub pure fn boolean(value: Bool) -> Mark { Mark {} }
pub pure fn real(value: f64) -> Mark { Mark {} }
type R = {
    wide Int { integer(9007199254740993) }
    bigger Int { integer(18446744073709551616) }
    character Int { letter('a') }
    string Int { text("a") }
    binary Int { bytes(b"\x00\xff") }
    enabled Int { boolean(true) }
    fraction Int { real(0.1) }
}
`)
	mod, _ := schema.Build(m, res, schema.Options{})
	out, err := schema.ProjectJSON(mod)
	if err != nil {
		t.Fatal(err)
	}
	back, err := schema.DecodeModule(out)
	if err != nil {
		t.Fatal(err)
	}
	again, err := schema.ProjectJSON(back)
	if err != nil {
		t.Fatal(err)
	}
	final, err := schema.DecodeModule(again)
	if err != nil || !reflect.DeepEqual(back, final) {
		t.Fatalf("round trip changed constants: %v", err)
	}
	for _, d := range back.Declarations {
		if d.Name != "R" {
			continue
		}
		number, ok := d.Fields[0].Metadata[0].Args[0].(json.Number)
		if !ok || number.String() != "9007199254740993" {
			t.Fatalf("integer precision lost: %#v", d.Fields[0].Metadata[0].Args[0])
		}
		wantKinds := []string{"int", "int", "char", "string", "bytes", "bool", "float"}
		wantValues := []string{"9007199254740993", "18446744073709551616", "a", "a", "00ff", "true", "0.1"}
		for i, f := range d.Fields {
			v := f.Metadata[0].Arguments[0]
			if v.Kind != wantKinds[i] || v.Value != wantValues[i] || v.Type == nil {
				t.Fatalf("%s: %+v", f.Name, v)
			}
		}
	}
}

func TestVariantPayloadIdentity(t *testing.T) {
	m, res := loadModule(t, "type Pair = Two(Int, String) | Named(first: Int, second: String)\n")
	mod, _ := schema.Build(m, res, schema.Options{})
	for _, d := range mod.Declarations {
		if d.Name != "Pair" {
			continue
		}
		seen := map[string]bool{}
		for _, v := range d.Variants {
			for _, p := range v.Payload {
				if seen[p.ID] {
					t.Fatalf("duplicate payload identity: %s", p.ID)
				}
				seen[p.ID] = true
			}
		}
		if !seen["main#type:Pair.Two.[0]"] || !seen["main#type:Pair.Two.[1]"] || !seen["main#type:Pair.Named.first"] {
			t.Fatalf("unexpected IDs: %v", seen)
		}
	}
}

func TestJSONOmitNoneCodecScope(t *testing.T) {
	m, res := loadModule(t, `import json from std/json
type Note = { value Int { json.omitNone() } }
`)
	_, byEntity := schema.Build(m, res, schema.Options{})
	for ent, d := range byEntity {
		if d.Name != "Note" {
			continue
		}
		if _, err := schema.GenerateDerive(res, sem.DeriveRequest{Decl: ent, Interface: "Encode"}); err == nil {
			t.Fatal("encoding omitNone on Int must fail")
		}
		if _, err := schema.GenerateDerive(res, sem.DeriveRequest{Decl: ent, Interface: "Decode"}); err != nil {
			t.Fatalf("output-only metadata changed decoding: %v", err)
		}
	}
}
