package sem_test

import (
	"fmt"
	"strings"
	"testing"

	"kigumi/internal/compiler/sem"
	"kigumi/internal/compiler/syntax"
	"kigumi/internal/devkit/semfixture"
	"kigumi/internal/lang/token"
	"kigumi/internal/toolchain/contract/schema"
)

func checkMetadata(t *testing.T, declaration, src string) *sem.Result {
	t.Helper()
	parse := func(path, src string) *sem.Package {
		tree := syntax.Parse(token.NewFile(path+"/main.kg", []byte(src)))
		if tree.HasErrors() {
			t.Fatalf("parse errors:\n%s", tree.Dump())
		}
		return &sem.Package{Path: path, Files: []*syntax.Tree{tree}}
	}
	packages := append(semfixture.LoadStd(t, "../../../std"), parse("app/meta", declaration), parse("app", "import tags from app/meta\n"+src))
	return sem.CheckWith(&sem.Module{Packages: packages}, schema.GenerateDerive)
}

func TestMetadataTargets(t *testing.T) {
	targets := []string{"", "declaration", "parameter", "field", "variant"}
	for _, target := range targets {
		declaration := fmt.Sprintf(`@schema(false, false, %q)
pub type Mark = { value String }
pub type Alias = alias Mark
pub pure fn tag(value: String) -> Alias { Mark { value: value } }
`, target)
		for _, tc := range []struct{ position, src string }{
			{"declaration", "@tags.tag(\"type\")\ntype R = { value Int }"},
			{"declaration", "@tags.tag(\"fn\")\nfn use() {}"},
			{"declaration", "@tags.tag(\"const\")\nconst value = 1"},
			{"declaration", "@tags.tag(\"static\")\nstatic value: Int = 1"},
			{"parameter", "fn use(@tags.tag(\"param\") value: Int) {}"},
			{"field", "type R = { value Int { tags.tag(\"field\") } }"},
			{"variant", "type R = A { tags.tag(\"variant\") } | B(Int)"},
		} {
			t.Run(target+"/"+tc.position, func(t *testing.T) {
				r := checkMetadata(t, declaration, tc.src)
				if target == "" || target == tc.position {
					if r.HasErrors() {
						t.Fatal(r.Render())
					}
				} else if out := r.Render(); !strings.Contains(out, "error[E1356]") || !strings.Contains(out, "help:") {
					t.Fatalf("expected target error with help:\n%s", out)
				}
			})
		}
	}
}

func TestMetadataUnknownTarget(t *testing.T) {
	r := checkMetadata(t, "@schema(false, false, \"unknown\")\npub type Mark = {}", "")
	if out := r.Render(); !strings.Contains(out, "error[E1355]") || !strings.Contains(out, "help:") {
		t.Fatal(out)
	}
}

func TestVariantMetadataValidation(t *testing.T) {
	for _, tc := range []struct{ name, declaration, src, code string }{
		{"omitted", "@schema\npub type Mark = {}\npub pure fn tag() -> Mark { Mark {} }", "type R = | A { tags.tag() }", ""},
		{"duplicate", "@schema\npub type Mark = {}\npub pure fn tag() -> Mark { Mark {} }", "type R = | A { tags.tag(), tags.tag() }", "E243"},
		{"alias_duplicate", "@schema\npub type Mark = {}\npub pure fn tag() -> Mark { Mark {} }", "import other from app/meta\ntype R = | A { tags.tag(), other.tag() }", "E243"},
		{"repeatable", "@schema(true, false, \"variant\")\npub type Mark = {}\npub pure fn tag() -> Mark { Mark {} }", "type R = | A { tags.tag(), tags.tag() }", ""},
		{"not_schema", "pub pure fn tag() -> Int { 1 }", "type R = | A { tags.tag() }", "E254"},
		{"unknown", "pub pure fn tag() -> Int { 1 }", "type R = | A { tags.missing() }", "E103"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := checkMetadata(t, tc.declaration, tc.src)
			if tc.code == "" {
				if r.HasErrors() {
					t.Fatal(r.Render())
				}
				return
			}
			if !strings.Contains(r.Render(), "error["+tc.code) {
				t.Fatal(r.Render())
			}
			if tc.name == "unknown" || tc.name == "not_schema" {
				found := false
				for id, e := range r.Entities {
					if e.Name != "R" || e.Kind != sem.EntType {
						continue
					}
					decl := schema.BuildOne(r, sem.EntityID(id))
					metadata := decl.Variants[0].Metadata
					if len(metadata) != 1 || !metadata[0].Unresolved || metadata[0].SchemaID != "" {
						t.Fatalf("invalid metadata must stay unresolved in Schema IR: %+v", metadata)
					}
					found = true
				}
				if !found {
					t.Fatal("missing declaration")
				}
			}
		})
	}
}

func TestMetadataUnsupportedPositions(t *testing.T) {
	for _, src := range []string{
		"@tags.tag()\ntype R = alias Int",
		"@tags.tag()\ncontext value: Int",
		"@tags.tag()\ninterface R { fn use(self) }",
		"interface R { @tags.tag()\nfn use(self) }",
		"interface R { fn use(self, @tags.tag() value: Int) }",
	} {
		r := checkMetadata(t, "@schema\npub type Mark = {}\npub pure fn tag() -> Mark { Mark {} }", src)
		if !strings.Contains(r.Render(), "error[E1357]") || strings.Contains(r.Render(), "error[E209]") {
			t.Fatalf("wrong unsupported metadata diagnostic: %s\n%s", src, r.Render())
		}
	}
}

func TestMetadataOverloads(t *testing.T) {
	declarations := `@schema(false, false, "declaration")
pub type DeclMark = {}
@schema(false, false, "field")
pub type FieldMark = {}
pub pure fn tag(x: Int) -> DeclMark { DeclMark {} }
pub pure fn tag(x: String) -> FieldMark { FieldMark {} }
`
	for _, src := range []string{
		"@tags.tag(\"x\")\ntype R = {}",
		"type R = { value Int { tags.tag(\"x\") } }",
		"import {tag} from app/meta\ntype R = { value Int { tag(\"x\") } }",
	} {
		r := checkMetadata(t, declarations, src)
		if !strings.Contains(r.Render(), "error[E1358]") {
			t.Fatalf("metadata overload was not rejected:\n%s", r.Render())
		}
	}
}
