package schema_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/cli/clitest"
	ir "kigumi/internal/toolchain/contract/schema"
	"kigumi/internal/toolchain/version"
)

func TestSchemaFormatSelection(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "mod.kg"), clitest.Manifest("format", ""), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "main.kg"), []byte("pub fn answer(value: Int) -> Int { value }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	std, _ := filepath.Abs("../../../../std")
	var defaultOutput string
	for _, flag := range []string{"", "--ir", "--ir=true", "--ir=false"} {
		name := flag
		if name == "" {
			name = "default"
		}
		t.Run(name, func(t *testing.T) {
			args := []string{"--std", std, "--target", "x86_64-linux", "schema"}
			if flag != "" {
				args = append(args, flag)
			}
			code, out, errOut := clitest.Execute(t, append(args, root)...)
			if code != 0 || errOut != "" {
				t.Fatalf("schema %s: exit %d, stderr %s", flag, code, errOut)
			}
			if flag == "--ir=false" {
				var legacy struct {
					FormatVersion int `json:"formatVersion"`
					Declarations  []struct {
						Signature string `json:"signature"`
					} `json:"declarations"`
				}
				if err := json.Unmarshal([]byte(out), &legacy); err != nil {
					t.Fatal(err)
				}
				if legacy.FormatVersion != version.SchemaFormatVersion || len(legacy.Declarations) != 1 || !strings.Contains(legacy.Declarations[0].Signature, "fn answer(value: Int) -> Int") {
					t.Fatalf("legacy projection changed: %s", out)
				}
				return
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
			if flag == "" {
				defaultOutput = out
			} else if out != defaultOutput {
				t.Fatalf("explicit IR differs from default:\n%s", out)
			}
		})
	}
}
