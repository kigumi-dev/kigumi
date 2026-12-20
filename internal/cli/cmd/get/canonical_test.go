package get_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/cli/clitest"
	"kigumi/internal/cli/session"
	"kigumi/internal/toolchain/module"
)

func TestGetCanonicalRevisions(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "github.com", "fixture", "libs")
	const prefix = "github.com/fixture/libs/"
	write := func(path, body string) {
		t.Helper()
		full := filepath.Join(repo, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	require := func(name, version string) string {
		return fmt.Sprintf("Require { name: %q, version: %q, url: %q }\n", prefix+name, module.TagCommit(version), "file://"+repo)
	}
	write("unicode/mod.kg", string(clitest.Manifest(prefix+"unicode", "")))
	write("unicode/value.kg", "pub fn value() -> String { \"first\" }\n")
	clitest.Git(t, repo, "init", "-q")
	commit := func(stamp string) string {
		t.Helper()
		t.Setenv("GIT_AUTHOR_DATE", stamp)
		t.Setenv("GIT_COMMITTER_DATE", stamp)
		clitest.Git(t, repo, "add", ".")
		clitest.Git(t, repo, "commit", "-q", "-m", "revision")
		return clitest.Git(t, repo, "rev-parse", "HEAD")
	}
	h0 := commit("2026-12-01T00:00:00Z")
	clitest.Git(t, repo, "tag", "unicode/v0.1.0")
	write("ansi/mod.kg", string(clitest.Manifest(prefix+"ansi", require("unicode", h0))))
	write("ansi/value.kg", "pub fn value() -> String { \"ansi\" }\n")
	h1 := commit("2026-12-01T00:01:00Z")
	write("style/mod.kg", string(clitest.Manifest(prefix+"style", require("ansi", h1))))
	write("style/value.kg", "pub fn value() -> String { \"style\" }\n")
	write("unicode/value.kg", "pub fn value() -> String { \"latest\" }\n")
	h2 := commit("2026-12-01T00:02:00Z")
	app := filepath.Join(root, "app")
	os.MkdirAll(app, 0o755)
	manifest := clitest.Manifest("app", require("style", h2)+require("ansi", h2)+require("unicode", h2))
	os.WriteFile(filepath.Join(app, "mod.kg"), manifest, 0o644)
	os.WriteFile(filepath.Join(app, "main.kg"), []byte("import unicode from github.com/fixture/libs/unicode\nprint unicode.value()\n"), 0o644)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	execute := func(args ...string) string {
		t.Helper()
		code, out, errOut := clitest.Execute(t, args...)
		if code != 0 {
			t.Fatalf("%v: exit %d %s%s", args, code, out, errOut)
		}
		return out
	}
	execute("--no-local", "get", app)
	state, err := module.ReadLockState(app, module.LockKindModule)
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Resolutions) != 5 || len(state.Locks) != 3 {
		t.Fatalf("incomplete evidence: %d resolutions, %d bindings", len(state.Resolutions), len(state.Locks))
	}
	for _, binding := range state.Locks {
		if binding.Commit.Hex != h2 {
			t.Fatalf("selected old commit: %+v", binding)
		}
	}
	if got, _ := os.ReadFile(filepath.Join(app, "mod.kg")); string(got) != string(manifest) {
		t.Fatal("get rewrote the manifest")
	}
	std, _ := filepath.Abs("../../../../std")
	if out := execute("--no-local", "--std", std, "run", app); out != "latest\n" {
		t.Fatal(out)
	}
	execute("--no-local", "mod", "verify", "-C", app)
	binary := filepath.Join(root, "app-native")
	execute("--no-local", "--std", std, "build", app, "-o", binary)
	if out, err := exec.Command(binary).CombinedOutput(); err != nil || string(out) != "latest\n" {
		t.Fatalf("native output=%q err=%v", out, err)
	}
	before, _ := os.ReadFile(filepath.Join(app, module.LockName))
	clitest.Git(t, repo, "tag", "unicode/v0.2.0")
	execute("--no-local", "get", app)
	after, _ := os.ReadFile(filepath.Join(app, module.LockName))
	if string(before) != string(after) {
		t.Fatal("ordinary get renormalized a recorded hash")
	}
	lock := state.LockView()
	unicode := lock.Entries[prefix+"unicode"]
	dir, err := module.CacheDir(session.CompilerOptions(), unicode.Require())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	execute("--no-local", "get", app)
	if after, _ := os.ReadFile(filepath.Join(app, module.LockName)); string(before) != string(after) {
		t.Fatal("cold restore changed the lock")
	}
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	execute("--no-local", "get", app)
	if after, _ := os.ReadFile(filepath.Join(app, module.LockName)); string(before) != string(after) {
		t.Fatal("fresh cache changed lock")
	}
	os.Rename(repo, repo+"-offline")
	execute("--no-local", "get", app)
	execute("--no-local", "mod", "verify", "-C", app)
	execute("--no-local", "mod", "vendor", "-C", app)
	previousCache := os.Getenv("XDG_CACHE_HOME")
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if out := execute("--no-local", "--std", std, "run", app); out != "latest\n" {
		t.Fatal(out)
	}
	t.Setenv("XDG_CACHE_HOME", previousCache)
	os.Rename(repo+"-offline", repo)
	os.RemoveAll(filepath.Join(app, "vendor"))
	execute("--no-local", "get", "--refresh-revisions", app)
	refreshed, err := module.ReadLock(app)
	if err != nil {
		t.Fatal(err)
	}
	if got := refreshed.Entries[prefix+"unicode"].Version; got != "v0.2.0" {
		t.Fatalf("refresh selected %s", got)
	}

	t.Run("transitive floor", func(t *testing.T) {
		write("ansi/mod.kg", string(clitest.Manifest(prefix+"ansi", require("unicode", h2))))
		h3 := commit("2026-12-01T00:03:00Z")
		os.WriteFile(filepath.Join(app, "mod.kg"), clitest.Manifest("app", require("ansi", h3)+require("unicode", h0)), 0o644)
		execute("--no-local", "get", app)
		lock, err := module.ReadLock(app)
		if err != nil {
			t.Fatal(err)
		}
		if got := lock.Entries[prefix+"unicode"]; got.Commit != module.TagCommit(h2) {
			t.Fatalf("root floor overrode transitive requirement: %+v", got)
		}
	})
	t.Run("tag and hash", func(t *testing.T) {
		os.WriteFile(filepath.Join(app, "mod.kg"), clitest.Manifest("app", require("ansi", h1)+require("unicode", "v0.2.0")), 0o644)
		os.RemoveAll(filepath.Join(app, "vendor"))
		execute("--no-local", "get", app)
		state, err := module.ReadLockState(app, module.LockKindModule)
		if err != nil {
			t.Fatal(err)
		}
		if got := state.LockView().Entries[prefix+"unicode"]; got.Version != "v0.2.0" || got.Commit != module.TagCommit(h2) {
			t.Fatalf("selection=%+v", got)
		}
	})
	t.Run("missing tag preserves lock", func(t *testing.T) {
		before, _ := os.ReadFile(filepath.Join(app, module.LockName))
		os.WriteFile(filepath.Join(app, "mod.kg"), clitest.Manifest("app", require("unicode", "v0.9.0")), 0o644)
		if code, _, _ := clitest.Execute(t, "--no-local", "get", app); code == 0 {
			t.Fatal("missing tag accepted")
		}
		after, _ := os.ReadFile(filepath.Join(app, module.LockName))
		if string(before) != string(after) {
			t.Fatal("failed get changed lock")
		}
	})
	t.Run("module cycle", func(t *testing.T) {
		write("unicode/mod.kg", string(clitest.Manifest(prefix+"unicode", require("ansi", h1))))
		h3 := commit("2026-12-01T00:04:00Z")
		os.WriteFile(filepath.Join(app, "mod.kg"), clitest.Manifest("app", require("unicode", h3)), 0o644)
		if code, _, errOut := clitest.Execute(t, "--no-local", "get", app); code == 0 || !strings.Contains(errOut, "dependency cycle") {
			t.Fatalf("cycle: exit %d %s", code, errOut)
		}
	})
}

func TestGetScriptRecordsRevisionLock(t *testing.T) {
	root := t.TempDir()
	repo := clitest.Monorepo(t, root)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	script := filepath.Join(root, "tool.kg")
	source := fmt.Sprintf("Toolchain { kigumi: Kigumi { version: \">=0.1\" } }\nRequire { name: \"github.com/kigumilang/exp/web\", version: \"v0.3.0\", url: %q }\nimport web from github.com/kigumilang/exp/web\nprint \"${web.serve()}\"\n", "file://"+repo)
	os.WriteFile(script, []byte(source), 0o644)
	if code, _, errOut := clitest.Execute(t, "--no-local", "get", script); code != 0 {
		t.Fatal(errOut)
	}
	state, err := module.ReadLockStateFile(script+".lock.kg", module.LockKindModule)
	if err != nil || len(state.Resolutions) != 1 {
		t.Fatalf("script lock: %+v %v", state, err)
	}
	os.Rename(repo, repo+"-offline")
	std, _ := filepath.Abs("../../../../std")
	if code, out, errOut := clitest.Execute(t, "--no-local", "--std", std, "run", script); code != 0 || out != "1\n" {
		t.Fatalf("script: exit %d %q %s", code, out, errOut)
	}
	empty := filepath.Join(root, "empty.kg")
	os.WriteFile(empty, []byte("print \"empty\"\n"), 0o644)
	if code, _, errOut := clitest.Execute(t, "get", "--lock", empty); code != 0 {
		t.Fatal(errOut)
	}
	state, err = module.ReadLockStateFile(empty+".lock.kg", module.LockKindModule)
	if err != nil || len(state.Locks) != 0 {
		t.Fatalf("empty script lock: %+v %v", state, err)
	}
}
