package mod_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/cli/clitest"
	"kigumi/internal/toolchain/module"
)

func TestCommandsAcceptResolutionRequested(t *testing.T) {
	root := t.TempDir()
	repo := clitest.Monorepo(t, root)
	app := filepath.Join(root, "app")
	os.MkdirAll(app, 0o755)
	requires := "Require {\n    name: \"github.com/kigumilang/exp/sgx\"\n    version: \"%s\"\n    url: \"file://%s\"\n}\nRequire {\n    name: \"github.com/kigumilang/exp/web\"\n    version: \"v0.3.0\"\n    url: \"file://%s\"\n}\n"
	short := module.TagCommit(clitest.Git(t, repo, "rev-parse", "HEAD"))
	os.WriteFile(filepath.Join(app, "mod.kg"), clitest.Manifest("app", fmt.Sprintf(requires, short, repo, repo)), 0o644)
	os.WriteFile(filepath.Join(app, "main.kg"), []byte("import enclave from github.com/kigumilang/exp/sgx/enclave\nprint enclave.hello()\n"), 0o644)
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	if code, out, errOut := clitest.Execute(t, "get", app); code != 0 {
		t.Fatalf("get: exit %d out %q err %q", code, out, errOut)
	}

	state, err := module.ReadLockState(app, module.LockKindModule)
	if err != nil {
		t.Fatal(err)
	}
	entry := state.LockView().Entries["github.com/kigumilang/exp/sgx"]
	if entry.Revision == nil || entry.Revision.Request.Version != short || entry.Version != "v0.1.0" {
		t.Fatalf("missing canonical evidence: %+v", entry)
	}

	if code, out, errOut := clitest.Execute(t, "mod", "verify", "-C", app); code != 0 || !strings.Contains(out, "ok") {
		t.Fatalf("verify complete lock: exit %d out %q err %q", code, out, errOut)
	}
	if code, out, errOut := clitest.Execute(t, "mod", "tidy", "-C", app); code != 0 {
		t.Fatalf("tidy complete lock: exit %d out %q err %q", code, out, errOut)
	}
	if code, out, errOut := clitest.Execute(t, "mod", "vendor", "-C", app); code != 0 {
		t.Fatalf("vendor complete lock: exit %d out %q err %q", code, out, errOut)
	}
	if _, err := os.Stat(filepath.Join(app, "vendor", "github.com", "kigumilang", "exp", "sgx")); err != nil {
		t.Fatalf("vendor did not copy the requested module: %v", err)
	}
}
