package doc_test

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/toolchain/contract/schema"
	"kigumi/internal/toolchain/driver"
	"kigumi/internal/tooling/doc"
)

func TestSchemaJSONMarshalError(t *testing.T) {
	_, err := doc.SchemaJSON([]doc.Declaration{{Name: "Bad", Attributes: []doc.Attribute{{Name: "tag", Args: []any{math.Inf(1)}}}}})
	if err == nil {
		t.Fatal("non-finite metadata must return an error")
	}
}

func TestLegacySchemaABIAndCanonicalMetadata(t *testing.T) {
	src := `import wire from std/json
import other from std/json
extern(C) {
    @wire.name("read")
    pub fn readValue() -> Int
}
export(C) {
    @other.name("write")
    pub fn writeValue() -> Int { 1 }
}
`
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "main.kg"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: "../../../std"})
	if err != nil {
		t.Fatal(err)
	}
	res, err := driver.Check(m)
	if err != nil || res.HasErrors() {
		t.Fatalf("%v\n%s", err, res.Render())
	}
	decls := doc.Declarations(m, res, "")
	if len(decls) != 2 {
		t.Fatalf("ABI declarations missing: %+v", decls)
	}
	for _, identity := range []string{"std/json.name", "std/json#fn:name"} {
		if len(doc.Declarations(m, res, identity)) != 2 {
			t.Fatalf("canonical filter %s lost declarations", identity)
		}
		ir, _ := schema.Build(m, res, schema.Options{Attr: identity})
		if len(ir.Declarations) != 2 {
			t.Fatalf("typed canonical filter %s lost declarations", identity)
		}
	}
	for i, d := range decls {
		if len(d.Attributes) != 1 {
			t.Fatalf("metadata missing: %+v", d)
		}
		a := d.Attributes[0]
		if a.SchemaID != "std/json#fn:name" || a.CanonicalName != "std/json.name" || len(a.Arguments) != 1 || a.Arguments[0].Kind != "string" {
			t.Fatalf("canonical metadata: %+v", a)
		}
		prefix := "wire."
		if i == 1 {
			prefix = "other."
		}
		if !strings.HasPrefix(a.Name, prefix) || len(doc.Declarations(m, res, a.Name)) != 1 {
			t.Fatalf("source-spelling compatibility: %+v", a)
		}
	}
}
