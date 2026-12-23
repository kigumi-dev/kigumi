package build_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/cli/clitest"
	"kigumi/internal/toolchain/module"
)

func TestBuildRunsGetAutomatically(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	dep := filepath.Join(root, "dep")
	app := filepath.Join(root, "app")
	for _, dir := range []string{dep, app} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dep, "mod.kg"), clitest.Manifest("example.com/dep", ""), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dep, "dep.kg"), []byte("pub fn v() -> Int {\n    7\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	clitest.Git(t, dep, "init", "-q")
	clitest.Git(t, dep, "add", "-A")
	clitest.Git(t, dep, "commit", "-q", "-m", "one")
	clitest.Git(t, dep, "tag", "v1.0.0")
	appManifest := clitest.Manifest("app", "Require {\n    name: \"example.com/dep\"\n    version: \"v1.0.0\"\n    url: \"file://"+dep+"\"\n}\n")
	if err := os.WriteFile(filepath.Join(app, "mod.kg"), appManifest, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, "main.kg"), []byte("import dep from example.com/dep\nprint \"${dep.v()}\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(app, module.LockName)); err == nil {
		t.Fatal("the fixture must start without a lock")
	}
	std, _ := filepath.Abs("../../../../std")
	code, out, errOut := clitest.Execute(t, "--std", std, "build", "--emit-llvm", app)
	if code != 0 {
		t.Fatalf("build with automatic get failed: exit %d\n%s%s", code, out, errOut)
	}
	for _, stage := range []string{"Resolving...", "Building..."} {
		if !strings.Contains(errOut, stage) {
			t.Errorf("build progress lacks %q:\n%s", stage, errOut)
		}
	}
	lock, err := module.ReadLock(app)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := lock.Entries["example.com/dep"]; !ok {
		t.Fatalf("build's automatic get did not lock the dependency: %+v", lock.Entries)
	}
	data, err := os.ReadFile(filepath.Join(app, module.LockName))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `format: "2"`) || !strings.Contains(string(data), `sha1-`) || !strings.Contains(string(data), `sha256-`) {
		t.Fatalf("auto-created lock is not format 2 SRI:\n%s", data)
	}
}

func TestBuildWithLocalReplacePreservesLock(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	dep := filepath.Join(root, "dep")
	localDep := filepath.Join(root, "localdep")
	app := filepath.Join(root, "app")
	for _, dir := range []string{dep, localDep, app} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dep, "mod.kg"), clitest.Manifest("example.com/dep", ""), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dep, "dep.kg"), []byte("pub fn v() -> Int {\n    7\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	clitest.Git(t, dep, "init", "-q")
	clitest.Git(t, dep, "add", "-A")
	clitest.Git(t, dep, "commit", "-q", "-m", "one")
	clitest.Git(t, dep, "tag", "v1.0.0")
	if err := os.WriteFile(filepath.Join(localDep, "mod.kg"), clitest.Manifest("example.com/dep", ""), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(localDep, "dep.kg"), []byte("pub fn v() -> Int {\n    9\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	appManifest := clitest.Manifest("app", "Require {\n    name: \"example.com/dep\"\n    version: \"v1.0.0\"\n    url: \"file://"+dep+"\"\n}\n")
	if err := os.WriteFile(filepath.Join(app, "mod.kg"), appManifest, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, "main.kg"), []byte("import dep from example.com/dep\nprint \"${dep.v()}\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out, errOut := clitest.Execute(t, "--no-local", "get", app); code != 0 {
		t.Fatalf("get: exit %d %s%s", code, out, errOut)
	}
	if err := os.WriteFile(filepath.Join(app, module.LocalName), []byte("Replace {\n    name: \"example.com/dep\"\n    path: \"../localdep\"\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	std, _ := filepath.Abs("../../../../std")
	if code, out, errOut := clitest.Execute(t, "--std", std, "build", "--emit-llvm", app); code != 0 {
		t.Fatalf("build with local replace failed: exit %d\n%s%s", code, out, errOut)
	}
	state, err := module.ReadLockState(app, module.LockKindModule)
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Locks) != 1 || len(state.Sources) != 1 || len(state.Resolutions) != 1 {
		t.Fatalf("build dropped the lock records of a replaced dependency: %+v", state)
	}
	if lock := state.LockView(); lock.Entries["example.com/dep"].Version != "v1.0.0" {
		t.Fatalf("preserved entry = %+v", lock.Entries["example.com/dep"])
	}
	if code, out, errOut := clitest.Execute(t, "--std", std, "run", "--no-local", app); code != 0 || strings.TrimSpace(out) != "7" {
		t.Fatalf("run --no-local after build = exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

func TestBuildReleaseDoesNotAutoFetchUnlockedDependency(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	dep := filepath.Join(root, "dep")
	app := filepath.Join(root, "app")
	for _, dir := range []string{dep, app} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dep, "mod.kg"), clitest.Manifest("example.com/dep", ""), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dep, "dep.kg"), []byte("pub fn v() -> Int {\n    7\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	clitest.Git(t, dep, "init", "-q")
	clitest.Git(t, dep, "add", "-A")
	clitest.Git(t, dep, "commit", "-q", "-m", "one")
	clitest.Git(t, dep, "tag", "v1.0.0")
	appManifest := clitest.Manifest("app", "Require {\n    name: \"example.com/dep\"\n    version: \"v1.0.0\"\n    url: \"file://"+dep+"\"\n}\n")
	if err := os.WriteFile(filepath.Join(app, "mod.kg"), appManifest, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, "main.kg"), []byte("import dep from example.com/dep\nprint \"${dep.v()}\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	std, _ := filepath.Abs("../../../../std")
	code, _, errOut := clitest.Execute(t, "--std", std, "build", "--release", "--emit-llvm", app)
	if code == 0 {
		t.Fatalf("release build accepted an unlocked dependency:\n%s", errOut)
	}
	if _, err := os.Stat(filepath.Join(app, module.LockName)); err == nil {
		t.Fatal("release build must not auto-create mod.lock.kg")
	}
}
