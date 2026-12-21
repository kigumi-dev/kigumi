package mod_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"kigumi/internal/cli/clitest"
	"kigumi/internal/toolchain/module"
)

func TestTidyRetainsBuildAndOtherPlatformImports(t *testing.T) {
	other := "windows"
	if runtime.GOOS == "windows" {
		other = "linux"
	}
	for _, source := range []string{"feature_" + runtime.GOOS + ".kg", "feature_" + other + ".kg", "build.kg"} {
		t.Run(source, func(t *testing.T) {
			root := t.TempDir()
			t.Setenv("XDG_CACHE_HOME", t.TempDir())
			contents := clitest.Manifest("app", `Require { name: "github.com/acme/lib", version: "v0.1.0" }`+"\n")
			if err := os.WriteFile(filepath.Join(root, "mod.kg"), contents, 0644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, "common.kg"), []byte("pub fn common() -> Int { 1 }\n"), 0644); err != nil {
				t.Fatal(err)
			}
			body := "import dep from github.com/acme/lib\npub fn platformValue() -> Int { dep.value() }\n"
			if source == "build.kg" {
				body = "import build from std/build\nimport dep from github.com/acme/lib\nfn configure(b: build.Builder) -> Void! { let app = b.executable(dep.name(), \".\", b.request().target())? }\n"
			}
			if err := os.WriteFile(filepath.Join(root, source), []byte(body), 0644); err != nil {
				t.Fatal(err)
			}
			code, _, stderr := clitest.Execute(t, "mod", "tidy", "-C", root)
			if code != 0 {
				t.Fatalf("tidy failed: %d %s", code, stderr)
			}
			mf, _, err := module.ReadModFile(root)
			if err != nil {
				t.Fatal(err)
			}
			if len(mf.Requires) != 1 {
				t.Fatalf("tidy removed dependency imported by %s: %s", source, stderr)
			}
		})
	}
}
