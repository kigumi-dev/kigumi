package sem_test

import (
	"fmt"
	"strings"
	"testing"

	"kigumi/internal/compiler/sem"
	"kigumi/internal/toolchain/contract/schema"
)

func TestMetadataConstructorArguments(t *testing.T) {
	for _, tc := range []struct{ name, signature, args, code string }{
		{"string", "(value: String)", `"key"`, ""},
		{"named", "(value: String)", `value: "key"`, ""},
		{"default", `(value: String = "key")`, "", ""},
		{"generic", "[T: Eq](value: T)", `"key"`, ""},
		{"generic_inference_conflict", "[T](first: T, second: T)", `"a", 2`, "E400"},
		{"generic_constraint", "[T: Error](value: T)", `"key"`, "E300"},
		{"integer", "(value: u128)", "18446744073709551616", ""},
		{"float_adoption", "(value: Float)", "1", ""},
		{"wrong_type", "(value: String)", "12", "E400"},
		{"missing", "(value: String)", "", "E501"},
		{"extra", "(value: String)", `"a", "b"`, "E501"},
		{"unknown_named", "(value: String)", `other: "key"`, "E1012"},
		{"duplicate_named", "(value: String, other: String)", `value: "a", value: "b"`, "E1013"},
		{"range", "(value: u8)", "256", "E402"},
		{"float_range", "(value: Float)", "1e400", "E402"},
		{"non_constant", "(value: String)", `"key".concat("other")`, "E238"},
		{"spread", "(value: String)", `...Array.of("key")`, "E1360"},
	} {
		for _, position := range []string{"field", "variant"} {
			t.Run(tc.name+"/"+position, func(t *testing.T) {
				declaration := "@schema\npub type Mark = {}\npub pure fn tag" + tc.signature + " -> Mark { Mark {} }"
				body := "type R = { value Int { tags.tag(" + tc.args + ") } }"
				if position == "variant" {
					body = "type R = | A { tags.tag(" + tc.args + ") }"
				}
				r := checkMetadata(t, declaration, body)
				if tc.code == "" && r.HasErrors() || tc.code != "" && !strings.Contains(r.Render(), "error["+tc.code+"]") {
					t.Fatalf("want %q:\n%s", tc.code, r.Render())
				}
				for id, e := range r.Entities {
					if e.Kind != sem.EntType || e.Name != "R" {
						continue
					}
					d := schema.BuildOne(r, sem.EntityID(id))
					var m schema.Metadata
					if position == "field" {
						m = d.Fields[0].Metadata[0]
					} else {
						m = d.Variants[0].Metadata[0]
					}
					if m.Unresolved != (tc.code != "") || (m.SchemaID == "") != m.Unresolved {
						t.Fatalf("metadata validity: %+v", m)
					}
					if tc.code == "" && (len(m.Arguments) != 1 || m.Arguments[0].Type == nil) {
						t.Fatalf("missing typed argument: %+v", m)
					}
				}
			})
		}
	}
}

func TestMetadataNamedDefaults(t *testing.T) {
	r := checkMetadata(t, `@schema
pub type Mark = {}
pub const fallback: String = "default"
pub pure fn tag(first: String, second: String = fallback) -> Mark { Mark {} }
`, `type R = { value Int { tags.tag(second: "b", first: "a") } }
type S = { value Int { tags.tag("a") } }`)
	if r.HasErrors() {
		t.Fatal(r.Render())
	}
	for id, e := range r.Entities {
		if e.Kind != sem.EntType || e.Name != "R" && e.Name != "S" {
			continue
		}
		m := schema.BuildOne(r, sem.EntityID(id)).Fields[0].Metadata[0]
		want := "[a b]"
		if e.Name == "S" {
			want = "[a default]"
		}
		if fmt.Sprint(m.Args) != want {
			t.Fatalf("%s: %v, want %s", e.Name, m.Args, want)
		}
	}
}

func TestInvalidSchemaTargetDoesNotCascade(t *testing.T) {
	r := checkMetadata(t, `@schema(false, false, "unknown")
pub type Mark = {}
pub pure fn tag() -> Mark { Mark {} }`, `type R = { value Int { tags.tag() } }`)
	if out := r.Render(); !strings.Contains(out, "E1355") || strings.Contains(out, "E1356") {
		t.Fatal(out)
	}
	for id, e := range r.Entities {
		if e.Kind == sem.EntType && e.Name == "R" {
			m := schema.BuildOne(r, sem.EntityID(id)).Fields[0].Metadata[0]
			if !m.Unresolved || m.SchemaID != "" {
				t.Fatalf("invalid schema became resolved: %+v", m)
			}
		}
	}
}

func TestMetadataArgumentsAtDeclarations(t *testing.T) {
	for _, src := range []string{
		"@tags.tag(12)\ntype R = {}",
		"@tags.tag(12)\nfn f() {}",
		"@tags.tag(12)\nconst value = 1",
		"@tags.tag(12)\nstatic value: Int = 1",
		"fn f(@tags.tag(12) value: Int) {}",
	} {
		r := checkMetadata(t, "@schema\npub type Mark = {}\npub pure fn tag(value: String) -> Mark { Mark {} }", src)
		if !strings.Contains(r.Render(), "error[E400]") {
			t.Fatalf("metadata argument ignored: %s\n%s", src, r.Render())
		}
	}
}
