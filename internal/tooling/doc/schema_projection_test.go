package doc_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/toolchain/contract/schema"
	"kigumi/internal/toolchain/driver"
)

func TestSchemaABIAndCanonicalMetadata(t *testing.T) {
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
	for _, filter := range []string{"std/json.name", "std/json#fn:name", "wire.name", "other.name"} {
		ir, _ := schema.Build(m, res, schema.Options{Attr: filter})
		want := 2
		if strings.HasPrefix(filter, "wire.") || strings.HasPrefix(filter, "other.") {
			want = 1
		}
		if len(ir.Declarations) != want {
			t.Fatalf("filter %s kept %d declarations, want %d", filter, len(ir.Declarations), want)
		}
	}
}
