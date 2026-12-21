package mod_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"kigumi/internal/cli/clitest"
)

func TestModJSONIncludesNativeAndHeaders(t *testing.T) {
	root := t.TempDir()
	contents := clitest.Manifest("app", "Native { define: [\"FEATURE=1\"] }\nHeader { path: \"native.h\", package: \"sdk\" }\n")
	if err := os.WriteFile(filepath.Join(root, "mod.kg"), contents, 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, stderr := clitest.Execute(t, "mod", "-C", root, "json")
	if code != 0 {
		t.Fatalf("mod json failed: %d %s", code, stderr)
	}
	var data map[string]any
	if err := json.Unmarshal([]byte(out), &data); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"native", "headers"} {
		if _, ok := data[name]; !ok {
			t.Errorf("mod json omitted %s declarations: %s", name, out)
		}
	}
}
