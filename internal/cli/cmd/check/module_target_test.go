package check_test

import (
	"os"
	"path/filepath"
	"testing"

	"kigumi/internal/cli/clitest"
)

// `kigumi check ./util` inside a module must keep that module: a multi-file
// subpackage with no main.kg is not a manifest-less root, so its import of a
// sibling package stays resolvable. The module root target is unchanged.
func TestCheckInternalSubpackageKeepsModule(t *testing.T) {
	t.Setenv("KIGUMI_PKG_CACHE", t.TempDir())
	root := t.TempDir()
	write := func(rel, src string) {
		t.Helper()
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("mod.kg", "Module {\n    name: \"example.com/app\"\n}\nToolchain {\n    kigumi: Kigumi {\n        version: \">=0.1\"\n    }\n}\n")
	write("other/other.kg", "pub fn other() -> Int {\n    1\n}\n")
	write("util/a.kg", "import {other} from example.com/app/other\n\npub fn a() -> Int {\n    other()\n}\n")
	write("util/b.kg", "pub fn b() -> Int {\n    2\n}\n")

	std := stdRoot(t)
	t.Chdir(root)
	for _, target := range []string{".", "./util"} {
		code, _, errOut := clitest.Execute(t, "--std", std, "check", target)
		if code != 0 || errOut != "" {
			t.Errorf("check %s = exit %d, stderr %q; want a clean module check", target, code, errOut)
		}
	}
}
