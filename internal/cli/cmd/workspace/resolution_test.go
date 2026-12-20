package workspace_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/cli/clitest"
	"kigumi/internal/cli/session"
	"kigumi/internal/toolchain/module"
)

func TestWorkspaceSharedResolutionAndLock(t *testing.T) {
	root := fixture(t)
	repo := clitest.Monorepo(t, t.TempDir())
	clitest.Git(t, repo, "tag", "web/v0.4.0")
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	write := func(path, text string) {
		t.Helper()
		p := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	req := func(version string) string {
		return fmt.Sprintf("Require { name: \"github.com/kigumilang/exp/web\", version: %q, url: %q }\n", version, "file://"+repo)
	}
	write("workspace.kg", "Workspace { format: \"1\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\nMember { path: \"b\" }\nMember { path: \"a\" }\nMember { path: \"c\" }\n")
	write("a/mod.kg", string(clitest.Manifest("example.com/a", req("v0.3.0"))))
	write("b/mod.kg", string(clitest.Manifest("example.com/b", req("v0.4.0")+"Require { name: \"example.com/c\", version: \"v0.0.0\" }\n")))
	write("c/mod.kg", string(clitest.Manifest("example.com/c", "")))
	write("a/mod.lock.kg", "member lock must stay unchanged\n")
	run := func(args ...string) string {
		t.Helper()
		args = append([]string{"workspace"}, args...)
		args = append(args, "-C", root)
		code, out, errOut := clitest.Execute(t, args...)
		if code != 0 {
			t.Fatalf("%v: exit %d %s%s", args, code, out, errOut)
		}
		return out
	}
	run("get")
	lockPath := filepath.Join(root, "workspace.lock.kg")
	state, err := module.ReadLockStateFile(lockPath, module.LockKindWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Locks) != 1 || state.Locks[0].Version.String() != "v0.4.0" || len(state.Resolutions) != 2 {
		t.Fatalf("state=%+v", state)
	}
	original, _ := os.ReadFile(lockPath)
	graph := run("graph", "--json")
	var data struct {
		Reachable map[string][]string `json:"reachable"`
		Selected  []struct {
			Key, Version string
			Source       struct{ Kind string }
		}
	}
	if err := json.Unmarshal([]byte(graph), &data); err != nil {
		t.Fatal(err)
	}
	if got := data.Reachable["example.com/a"]; len(got) != 1 || got[0] != "github.com/kigumilang/exp/web" {
		t.Fatalf("sibling leaked: %s", graph)
	}
	if got := data.Reachable["example.com/b"]; len(got) != 2 {
		t.Fatal(graph)
	}
	run("verify")
	run("get")
	again, _ := os.ReadFile(lockPath)
	if string(original) != string(again) {
		t.Fatal("unchanged get rewrote lock")
	}
	if got, _ := os.ReadFile(filepath.Join(root, "a/mod.lock.kg")); string(got) != "member lock must stay unchanged\n" {
		t.Fatal("member lock changed")
	}
	if err := os.Rename(repo, repo+"-offline"); err != nil {
		t.Fatal(err)
	}
	defer os.Rename(repo+"-offline", repo)
	run("get", "--offline")
	run("verify")
	write("a/main.kg", "print \"edited source\"\n")
	run("verify")
	write("c/mod.kg", string(clitest.Manifest("example.com/c", ""))+"// manifest change\n")
	if code, _, errOut := clitest.Execute(t, "workspace", "verify", "-C", root); code == 0 || !strings.Contains(errOut, "stale") {
		t.Fatalf("stale verify: %d %s", code, errOut)
	}
	run("get", "--offline")
	if err := os.Remove(lockPath); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := clitest.Execute(t, "workspace", "verify", "-C", root); code == 0 || !strings.Contains(errOut, "workspace get") {
		t.Fatalf("member lock fallback: %d %s", code, errOut)
	}
	if code, _, _ := clitest.Execute(t, "workspace", "get", "--offline", "-C", root); code == 0 {
		t.Fatal("offline invented revision evidence")
	}
}

func TestWorkspaceGetEmptyAndFailedFetch(t *testing.T) {
	root := fixture(t)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if code, _, errOut := clitest.Execute(t, "workspace", "get", "-C", root, "--offline"); code != 0 {
		t.Fatal(errOut)
	}
	lockPath := filepath.Join(root, "workspace.lock.kg")
	before, err := os.ReadFile(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	state, err := module.ReadLockStateFile(lockPath, module.LockKindWorkspace)
	if err != nil || len(state.Locks) != 0 {
		t.Fatalf("empty lock=%+v %v", state, err)
	}
	repo := clitest.Monorepo(t, t.TempDir())
	src := clitest.Manifest("example.com/a", fmt.Sprintf("Require { name: \"github.com/kigumilang/exp/web\", version: \"v0.9.0\", url: %q }\n", "file://"+repo))
	if err := os.WriteFile(filepath.Join(root, "a/mod.kg"), src, 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := clitest.Execute(t, "workspace", "get", "-C", root); code == 0 || !strings.Contains(errOut, "does not name a commit") {
		t.Fatalf("missing tag: %d %s", code, errOut)
	}
	after, _ := os.ReadFile(lockPath)
	if string(before) != string(after) {
		t.Fatal("failed fetch changed lock")
	}
	if _, err := os.Stat(lockPath + ".writing"); !os.IsNotExist(err) {
		t.Fatalf("writer marker leaked: %v", err)
	}
}

func TestWorkspaceAliasBindingsAndStrictVerification(t *testing.T) {
	root := fixture(t)
	repo := clitest.Monorepo(t, t.TempDir())
	clitest.Git(t, repo, "tag", "web/v0.4.0")
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	req := func(alias, version string) string {
		return fmt.Sprintf("Require { name: \"github.com/kigumilang/exp/web\", alias: %q, version: %q, url: %q }\n", alias, version, "file://"+repo)
	}
	src := clitest.Manifest("example.com/a", req("web_old", "v0.3.0")+req("web_new", "v0.4.0"))
	if err := os.WriteFile(filepath.Join(root, "a/mod.kg"), src, 0o644); err != nil {
		t.Fatal(err)
	}
	run := func(command string) {
		t.Helper()
		if code, _, errOut := clitest.Execute(t, "workspace", command, "-C", root); code != 0 {
			t.Fatal(errOut)
		}
	}
	run("get")
	run("verify")
	path := filepath.Join(root, "workspace.lock.kg")
	state, err := module.ReadLockStateFile(path, module.LockKindWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Locks) != 2 || state.Locks[0].Alias == state.Locks[1].Alias {
		t.Fatalf("alias binding lost: %+v", state.Locks)
	}
	extra := state.Locks[0]
	extra.Alias = "unused"
	state.Locks = append(state.Locks, extra)
	if err := module.WriteLockStateFile(path, state); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := clitest.Execute(t, "workspace", "verify", "-C", root); code == 0 || !strings.Contains(errOut, "unselected dependency") {
		t.Fatalf("extra binding: %d %s", code, errOut)
	}
	run("get")
	run("verify")
	state, err = module.ReadLockStateFile(path, module.LockKindWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	e := state.LockView().Entries["web_old"]
	dir, err := module.CacheDir(session.CompilerOptions(), e.Require())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "web.kg"), []byte("edited cache\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := clitest.Execute(t, "workspace", "verify", "-C", root); code == 0 || !strings.Contains(errOut, "does not match its lock") {
		t.Fatalf("cache mismatch: %d %s", code, errOut)
	}
}
