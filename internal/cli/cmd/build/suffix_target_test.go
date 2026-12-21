package build_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/cli/clitest"
)

func TestBuildDirectoryEndingInKgUsesBuildProgram(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", filepath.Join(root, "xdg"))
	t.Setenv("KIGUMI_PKG_CACHE", filepath.Join(root, "pkg"))
	project := filepath.Join(root, "project.kg")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(rel, body string) {
		t.Helper()
		path := filepath.Join(project, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("mod.kg", string(clitest.Manifest("app", "")))
	write("main.kg", "print \"ok\"\n")
	write("build.kg", "import build from std/build\n\nfn configure(b: build.Builder) -> Void! {\n    let app = b.executable(\"app\", \".\", b.request().target())?\n}\n")
	std, _ := filepath.Abs("../../../../std")
	code, out, errOut := clitest.Execute(t, "--std", std, "build", "--offline", "--plan", project)
	if code != 0 || !strings.Contains(out, `"name": "app"`) {
		t.Fatalf("build --plan on directory ending .kg: exit %d stdout %q stderr %q", code, out, errOut)
	}
	code, out, errOut = clitest.Execute(t, "--std", std, "build", "--release", "--offline", "--plan", project)
	if code != 0 || !strings.Contains(out, `"name": "app"`) {
		t.Fatalf("release build --plan on directory ending .kg: exit %d stdout %q stderr %q", code, out, errOut)
	}
}
