package schema_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"kigumi/internal/cli/clitest"
	ir "kigumi/internal/toolchain/contract/schema"
	"kigumi/internal/toolchain/version"
)

func TestSchemaOutputIsTypedIR(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "mod.kg"), clitest.Manifest("format", ""), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "main.kg"), []byte("pub fn answer(value: Int) -> Int { value }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	std, _ := filepath.Abs("../../../../std")
	args := []string{"--std", std, "--target", "x86_64-linux", "schema", root}
	code, out, errOut := clitest.Execute(t, args...)
	if code != 0 || errOut != "" {
		t.Fatalf("schema: exit %d, stderr %s", code, errOut)
	}
	var typed ir.Module
	if err := json.Unmarshal([]byte(out), &typed); err != nil {
		t.Fatal(err)
	}
	if typed.Envelope.Format != "kigumi.schema" || typed.Envelope.Major != version.SchemaIRFormatMajor || typed.Envelope.Minor != version.SchemaIRFormatMinor || typed.Envelope.Target != "x86_64-linux" {
		t.Fatalf("typed envelope: %+v", typed.Envelope)
	}
	if len(typed.Declarations) != 1 || typed.Declarations[0].ID != "format#fn:answer" || typed.Declarations[0].Return == nil {
		t.Fatalf("typed declaration: %s", out)
	}
}
