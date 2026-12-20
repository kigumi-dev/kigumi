package get_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/cli/clitest"
)

// An old headerless lock must not block `get`: get is exactly what regenerates
// it. A lock from a newer format is refused rather than downgraded.
func TestGetReplacesUnreadableLock(t *testing.T) {
	for _, tc := range []struct {
		name    string
		lock    string
		refused bool
	}{
		{
			name: "headerless old lock",
			lock: "Lock {\n    name: \"github.com/kigumilang/exp/sgx\"\n    version: \"v0.1.0\"\n    commit: \"sha1-AAAAAAAAAAAAAAAAAAAAAAAAAAA=\"\n    hash: \"sha256-AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=\"\n}\n",
		},
		{
			name:    "unknown future format",
			lock:    "ModuleLock {\n    format: \"9\"\n    resolver: \"ordered-v1\"\n    inputs: \"sha256-AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=\"\n}\n",
			refused: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			repo := clitest.Monorepo(t, root)
			app := filepath.Join(root, "app")
			os.MkdirAll(app, 0o755)
			os.WriteFile(filepath.Join(app, "mod.kg"), clitest.Manifest("app", "Require {\n    name: \"github.com/kigumilang/exp/sgx\"\n    version: \"v0.1.0\"\n    url: \"file://"+repo+"\"\n}\n"), 0o644)
			os.WriteFile(filepath.Join(app, "main.kg"), []byte("import enclave from github.com/kigumilang/exp/sgx/enclave\nprint enclave.hello()\n"), 0o644)
			os.WriteFile(filepath.Join(app, "mod.lock.kg"), []byte(tc.lock), 0o644)
			t.Setenv("XDG_CACHE_HOME", t.TempDir())

			code, out, errOut := clitest.Execute(t, "get", app)
			if tc.refused {
				if code == 0 {
					t.Fatalf("get downgraded a future-format lock: out %q err %q", out, errOut)
				}
				lock, err := os.ReadFile(filepath.Join(app, "mod.lock.kg"))
				if err != nil {
					t.Fatal(err)
				}
				if string(lock) != tc.lock {
					t.Fatalf("future-format lock was changed:\n%s", lock)
				}
				return
			}
			if code != 0 {
				t.Fatalf("get over an unreadable lock: exit %d out %q err %q", code, out, errOut)
			}
			lock, err := os.ReadFile(filepath.Join(app, "mod.lock.kg"))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(string(lock), "ModuleLock {\n    format: \"2\"") {
				t.Fatalf("get did not replace the old lock:\n%s", lock)
			}
			std, _ := filepath.Abs("../../../../std")
			if code, out, errOut := clitest.Execute(t, "--std", std, "run", app); code != 0 || out != "hi\n" {
				t.Fatalf("run after regeneration: exit %d out %q err %q", code, out, errOut)
			}
		})
	}
}
