package get_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/cli/clitest"
)

func TestGetWarnsOnToolchainMismatchWithoutUpdatingManifest(t *testing.T) {
	std, _ := filepath.Abs("../../../../std")
	app := t.TempDir()
	manifest := "Module { name: \"app\" }\nToolchain { kigumi: Kigumi { version: \">=99.0\" } }\n"
	if err := os.WriteFile(filepath.Join(app, "mod.kg"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	code, out, errOut := clitest.Execute(t, "--std", std, "get", app)
	if code != 0 {
		t.Fatalf("get with version mismatch: exit %d stdout %q stderr %q", code, out, errOut)
	}
	if !strings.Contains(errOut, "warning") || !strings.Contains(errOut, "needs kigumi >=99.0") {
		t.Fatalf("get did not warn about the toolchain mismatch: %q", errOut)
	}
	got, err := os.ReadFile(filepath.Join(app, "mod.kg"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != manifest {
		t.Fatalf("get changed the manifest:\n%s", got)
	}
}
