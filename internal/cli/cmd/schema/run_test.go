package schema_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/cli/clitest"
)

// TestSchema lists declarations with their metadata attributes.
func TestSchema(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "web"), 0o755)
	os.WriteFile(filepath.Join(root, "mod.kg"), clitest.Manifest("app", ""), 0o644)
	os.WriteFile(filepath.Join(root, "web", "web.kg"), []byte("@schema\npub type Metadata = {\n    tag String\n}\n\npub pure fn get(path: String) -> Metadata {\n    Metadata { tag: path }\n}\n\npub pure fn param(name: String) -> Metadata {\n    Metadata { tag: name }\n}\n"), 0o644)
	os.WriteFile(filepath.Join(root, "main.kg"), []byte("import web from app/web\n\n@web.get(\"/users/:id\")\nfn show(@web.param(\"id\") id: Int) -> Int {\n    id\n}\n\nfn helper() -> Int {\n    1\n}\n\nprint \"${show(1)} ${helper()}\"\n"), 0o644)
	std, _ := filepath.Abs("../../../../std")
	code, out, errOut := clitest.Execute(t, "--std", std, "schema", "--attr", "web.get", root)
	if code != 0 {
		t.Fatalf("schema: %s", errOut)
	}
	for _, want := range []string{"\"name\": \"show\"", "\"name\": \"web.get\"", "\"/users/:id\"", "\"name\": \"web.param\""} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "helper") {
		t.Errorf("--attr should filter out undecorated declarations:\n%s", out)
	}
}

// TestSchemaIR lists the versioned typed Schema IR projection .
func TestSchemaIR(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "web"), 0o755)
	os.WriteFile(filepath.Join(root, "mod.kg"), clitest.Manifest("app", ""), 0o644)
	os.WriteFile(filepath.Join(root, "web", "web.kg"), []byte("@schema\npub type Metadata = {\n    tag String\n}\n\npub pure fn get(path: String) -> Metadata {\n    Metadata { tag: path }\n}\n\npub pure fn param(name: String) -> Metadata {\n    Metadata { tag: name }\n}\n"), 0o644)
	os.WriteFile(filepath.Join(root, "main.kg"), []byte("import web from app/web\n\n@web.get(\"/users/:id\")\nfn show(@web.param(\"id\") id: Int) -> Int {\n    id\n}\n"), 0o644)
	std, _ := filepath.Abs("../../../../std")
	code, out, errOut := clitest.Execute(t, "--std", std, "--target", "x86_64-linux", "schema", root)
	if code != 0 {
		t.Fatalf("schema: %s", errOut)
	}
	for _, want := range []string{"\"format\": \"kigumi.schema\"", "\"name\": \"show\"", "\"schemaId\"", "\"name\": \"web.get\"", "\"id\": \"app#fn:show\"", "\"target\": \"x86_64-linux\""} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s in:\n%s", want, out)
		}
	}
}

// TestSchemaAllowErrorsUnresolved checks `--allow-errors` marks metadata the
// checker could not resolve instead of dropping it.
func TestSchemaAllowErrorsUnresolved(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "web"), 0o755)
	os.WriteFile(filepath.Join(root, "mod.kg"), clitest.Manifest("app", ""), 0o644)
	// web.get returns a type without `@schema`, so E254 makes it unresolvable.
	os.WriteFile(filepath.Join(root, "web", "web.kg"), []byte("pub type Metadata = {\n    tag String\n}\n\npub pure fn get(path: String) -> Metadata {\n    Metadata { tag: path }\n}\n\npub type Row = {\n    id Int {\n        get(\"x\")\n    }\n}\n"), 0o644)
	os.WriteFile(filepath.Join(root, "main.kg"), []byte("import web from app/web\n\n@web.get(\"/users/:id\")\nfn show() -> Int {\n    1\n}\n\nprint \"${show()}\"\n"), 0o644)
	std, _ := filepath.Abs("../../../../std")

	// The typed IR marks the same item unresolved instead of leaving a
	// metadata entry that looks like a resolved schema with no identity.
	code, out, errOut := clitest.Execute(t, "--std", std, "--target", "x86_64-linux", "schema", "--allow-errors", root)
	if code != 0 {
		t.Fatalf("schema --allow-errors: exit %d, stderr %s", code, errOut)
	}
	if !strings.Contains(errOut, "E254") {
		t.Errorf("schema --allow-errors should still report E254 on stderr:\n%s", errOut)
	}
	var ir struct {
		Declarations []struct {
			Name     string `json:"name"`
			Metadata []struct {
				Name       string `json:"name"`
				Unresolved bool   `json:"unresolved"`
			} `json:"metadata"`
		} `json:"declarations"`
	}
	if err := json.Unmarshal([]byte(out), &ir); err != nil {
		t.Fatalf("schema output did not parse: %v\n%s", err, out)
	}
	foundIR := false
	for _, d := range ir.Declarations {
		if d.Name != "show" {
			continue
		}
		for _, m := range d.Metadata {
			if m.Name == "web.get" && m.Unresolved {
				foundIR = true
			}
		}
	}
	if !foundIR {
		t.Errorf("schema did not mark web.get unresolved:\n%s", out)
	}

	// --attr still finds a declaration when the requested attribute is the
	// one that could not be resolved.
	code, out, errOut = clitest.Execute(t, "--std", std, "--target", "x86_64-linux", "schema", "--allow-errors", "--attr", "web.get", root)
	if code != 0 {
		t.Fatalf("schema --allow-errors --attr: exit %d, stderr %s", code, errOut)
	}
	if !strings.Contains(out, "\"name\": \"show\"") || strings.Contains(out, "\"name\": \"Row\"") {
		t.Errorf("--attr web.get must keep show and drop Row:\n%s", out)
	}
}

// TestSchemaResolvedMetadataUnchanged checks a resolvable attribute still
// appears as a plain attribute with no unresolved list.
func TestSchemaResolvedMetadataUnchanged(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "web"), 0o755)
	os.WriteFile(filepath.Join(root, "mod.kg"), clitest.Manifest("app", ""), 0o644)
	os.WriteFile(filepath.Join(root, "web", "web.kg"), []byte("@schema\npub type Metadata = {\n    tag String\n}\n\npub pure fn get(path: String) -> Metadata {\n    Metadata { tag: path }\n}\n"), 0o644)
	os.WriteFile(filepath.Join(root, "main.kg"), []byte("import web from app/web\n\n@web.get(\"/users/:id\")\nfn show() -> Int {\n    1\n}\n"), 0o644)
	std, _ := filepath.Abs("../../../../std")
	code, out, errOut := clitest.Execute(t, "--std", std, "schema", root)
	if code != 0 {
		t.Fatalf("schema: %s", errOut)
	}
	if strings.Contains(out, "\"unresolved\": true") {
		t.Errorf("resolved metadata must not be marked unresolved:\n%s", out)
	}
	if !strings.Contains(out, "\"name\": \"web.get\"") {
		t.Errorf("missing resolved attribute:\n%s", out)
	}
}

func TestEmptySchemaDeclarationList(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "mod.kg"), clitest.Manifest("empty", ""), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "main.kg"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	std, _ := filepath.Abs("../../../../std")
	for _, flag := range []string{""} {
		args := []string{"--std", std, "schema"}
		if flag != "" {
			args = append(args, flag)
		}
		code, out, errOut := clitest.Execute(t, append(args, root)...)
		if code != 0 {
			t.Fatalf("schema %s: %s", flag, errOut)
		}
		var doc map[string]json.RawMessage
		if err := json.Unmarshal([]byte(out), &doc); err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(string(doc["declarations"])); got != "[]" {
			t.Fatalf("schema %s declarations = %s", flag, got)
		}
	}
}

// TestSchemaEmptyModuleScope checks a module without sources prints empty arrays, never null.
func TestSchemaEmptyModuleScope(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "mod.kg"), clitest.Manifest("nosrc", ""), 0o644)
	std, _ := filepath.Abs("../../../../std")
	code, out, errOut := clitest.Execute(t, "--std", std, "schema", root)
	if code != 0 {
		t.Fatalf("schema: %s", errOut)
	}
	if strings.Contains(out, "null") || !strings.Contains(out, "\"scope\": []") {
		t.Errorf("scope must be an empty array:\n%s", out)
	}
}
