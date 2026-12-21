package module_test

import (
	"os"
	"path/filepath"
	"testing"

	"kigumi/internal/toolchain/module"
)

func TestAppendScriptRequireToInlineScript(t *testing.T) {
	for _, source := range []string{
		`Toolchain { kigumi: Kigumi { version: ">=0.1" } }; let x = 1` + "\n",
		`Toolchain { kigumi: Kigumi { version: ">=0.1" } }` + "\nlet x = 1\n",
	} {
		path := filepath.Join(t.TempDir(), "main.kg")
		if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, has, err := module.ReadScriptManifest(path); err != nil || !has {
			t.Fatalf("initial script: %v %v", has, err)
		}
		if err := module.AppendScriptRequire(path, module.Require{Name: "example.com/acme/lib", Version: "v0.1.0"}); err != nil {
			t.Fatalf("append: %v", err)
		}
		mf, _, err := module.ReadScriptManifest(path)
		after, _ := os.ReadFile(path)
		if err != nil || len(mf.Requires) != 1 {
			t.Errorf("successful add lost requirement: manifest=%+v err=%v content=%s", mf, err, after)
		}
	}
}
