package schema_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/cli/clitest"
	ir "kigumi/internal/toolchain/contract/schema"
)

func TestSchemaVariantMetadata(t *testing.T) {
	for _, tc := range []struct{ name, schema, call, args, diagnostic string }{
		{"resolved", "@schema(false, false, \"variant\")", "tag", `"idle"`, ""},
		{"wrong_target", "@schema(false, false, \"field\")", "tag", `"idle"`, "E1356"},
		{"not_schema", "", "tag", `"idle"`, "E254"},
		{"wrong_type", "@schema", "tag", "12", "E400"},
		{"wrong_arity", "@schema", "tag", "", "E501"},
		{"unresolved", "@schema", "missing", `"idle"`, "E100"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			src := tc.schema + "\ntype Mark = { value String }\npure fn tag(value: String) -> Mark { Mark { value: value } }\ntype Event = | Idle { " + tc.call + "(" + tc.args + ") }\n"
			if err := os.WriteFile(filepath.Join(root, "main.kg"), []byte(src), 0o644); err != nil {
				t.Fatal(err)
			}
			std, _ := filepath.Abs("../../../../std")
			args := []string{"--std", std, "schema"}
			if tc.diagnostic != "" {
				args = append(args, "--allow-errors")
			}
			code, out, errOut := clitest.Execute(t, append(args, root)...)
			if code != 0 || (tc.diagnostic != "" && !strings.Contains(errOut, tc.diagnostic)) {
				t.Fatalf("exit %d: %s", code, errOut)
			}
			var typed ir.Module
			if err := json.Unmarshal([]byte(out), &typed); err != nil {
				t.Fatal(err)
			}
			found := false
			for _, decl := range typed.Declarations {
				if decl.Name != "Event" {
					continue
				}
				metadata := decl.Variants[0].Metadata
				if len(metadata) != 1 || metadata[0].Name != tc.call || metadata[0].Unresolved != (tc.diagnostic != "") {
					t.Fatalf("IR metadata: %+v", metadata)
				}
				if (metadata[0].SchemaID == "") != (tc.diagnostic != "") {
					t.Fatalf("IR identity: %+v", metadata)
				}
				found = true
			}
			if !found {
				t.Fatal("missing typed Event declaration")
			}
		})
	}
}
