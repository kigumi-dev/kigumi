package get_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"kigumi/internal/cli/clitest"
	"kigumi/internal/cli/session"
	"kigumi/internal/toolchain/module"
)

// A pseudo-version names a commit, not a git ref. `get` must fetch the commit
// its revision suffix identifies and cache it under that pseudo-version.
func TestGetPseudoVersion(t *testing.T) {
	root := t.TempDir()
	repo := clitest.Monorepo(t, root)
	name := "github.com/kigumilang/exp/sgx"
	head := clitest.Git(t, repo, "rev-parse", "HEAD")
	commit, err := module.ParseFullCommitHex(head)
	if err != nil {
		t.Fatal(err)
	}
	seconds, err := strconv.ParseInt(clitest.Git(t, repo, "show", "-s", "--format=%ct", "HEAD"), 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	pseudo, err := module.NewPseudoVersion(name, nil, time.Unix(seconds, 0).UTC(), commit)
	if err != nil {
		t.Fatal(err)
	}

	app := filepath.Join(root, "app")
	os.MkdirAll(app, 0o755)
	os.WriteFile(filepath.Join(app, "mod.kg"), clitest.Manifest("app", "Require {\n    name: \""+name+"\"\n    version: \""+pseudo.String()+"\"\n    url: \"file://"+repo+"\"\n}\n"), 0o644)
	os.WriteFile(filepath.Join(app, "main.kg"), []byte("import enclave from github.com/kigumilang/exp/sgx/enclave\nprint enclave.hello()\n"), 0o644)
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)

	if code, out, errOut := clitest.Execute(t, "get", app); code != 0 {
		t.Fatalf("get pseudo-version: exit %d out %q err %q", code, out, errOut)
	}
	locked, err := module.ReadLock(app)
	if err != nil {
		t.Fatal(err)
	}
	cached, err := module.CacheDir(session.CompilerOptions(), locked.Entries[name].Require())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(cached, "enclave", "enclave.kg")); err != nil {
		t.Fatalf("pseudo-version commit was not cached at %s: %v", cached, err)
	}
	lock, err := os.ReadFile(filepath.Join(app, "mod.lock.kg"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(lock), "version: \""+pseudo.String()+"\"") {
		t.Fatalf("lock lost the requested pseudo-version:\n%s", lock)
	}
	std, _ := filepath.Abs("../../../../std")
	if code, out, errOut := clitest.Execute(t, "--std", std, "run", app); code != 0 || out != "hi\n" {
		t.Fatalf("run pseudo-version: exit %d out %q err %q", code, out, errOut)
	}
	if code, _, errOut := clitest.Execute(t, "get", "-u", app); code != 0 {
		t.Fatalf("get -u pseudo-version: exit %d err %q", code, errOut)
	}
}
