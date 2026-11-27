package mod_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"kigumi/internal/cli/clitest"
	"kigumi/internal/toolchain/module"
)

// A lock whose complete Source/Resolution records the manifest's short hash
// must read back through LockView as that request; verify, tidy and vendor all
// compare it with the Require and must not report it unlocked.
func TestCommandsAcceptResolutionRequested(t *testing.T) {
	root := t.TempDir()
	repo := clitest.Monorepo(t, root)
	app := filepath.Join(root, "app")
	os.MkdirAll(app, 0o755)
	requires := "Require {\n    name: \"github.com/kigumilang/exp/sgx\"\n    version: \"%s\"\n    url: \"file://%s\"\n}\nRequire {\n    name: \"github.com/kigumilang/exp/web\"\n    version: \"v0.3.0\"\n    url: \"file://%s\"\n}\n"
	short := clitest.Git(t, repo, "rev-parse", "--short=9", "HEAD")
	os.WriteFile(filepath.Join(app, "mod.kg"), clitest.Manifest("app", fmt.Sprintf(requires, short, repo, repo)), 0o644)
	os.WriteFile(filepath.Join(app, "main.kg"), []byte("import enclave from github.com/kigumilang/exp/sgx/enclave\nprint enclave.hello()\n"), 0o644)
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	if code, out, errOut := clitest.Execute(t, "get", app); code != 0 {
		t.Fatalf("get: exit %d out %q err %q", code, out, errOut)
	}

	// Promote the short-hash entry to the complete Source/Resolution form, as
	// a resolver with commit-time evidence would write it.
	state, err := module.ReadLockState(app, module.LockKindModule)
	if err != nil {
		t.Fatal(err)
	}
	var idx = -1
	for i, b := range state.Locks {
		if b.Name == "github.com/kigumilang/exp/sgx" {
			idx = i
		}
	}
	if idx < 0 {
		t.Fatalf("sgx not locked: %+v", state.Locks)
	}
	b := state.Locks[idx]
	if b.Requested != short {
		t.Fatalf("locked request = %q, want %q", b.Requested, short)
	}
	_, subdir, ok := module.RepoOf(module.Require{Name: b.Name, URL: b.URL})
	if !ok {
		t.Fatal("cannot derive source identity")
	}
	identity, err := module.NewSourceIdentity(b.Name, b.URL, subdir)
	if err != nil {
		t.Fatal(err)
	}
	seconds, err := strconv.ParseInt(clitest.Git(t, repo, "show", "-s", "--format=%ct", b.Commit.Hex), 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	tm := time.Unix(seconds, 0).UTC()
	pseudo, err := module.NewPseudoVersion(identity.Name, nil, tm, b.Commit)
	if err != nil {
		t.Fatal(err)
	}
	sourceID := module.LockSourceID(identity)
	resID := module.LockResolutionID(sourceID, b.Requested)
	state.Sources = []module.LockSource{{ID: sourceID, Identity: identity}}
	state.Resolutions = []module.LockResolution{{
		ID:        resID,
		SourceID:  sourceID,
		Requested: b.Requested,
		Version:   pseudo,
		Commit:    b.Commit,
		Time:      tm,
		Manifest:  "h1:" + strings.Repeat("d", 64),
	}}
	b.Requested = ""
	b.SourceID = sourceID
	b.ResolutionID = resID
	b.Version = pseudo
	state.Locks[idx] = b
	if err := module.WriteLockState(app, state); err != nil {
		t.Fatalf("write complete lock: %v", err)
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
