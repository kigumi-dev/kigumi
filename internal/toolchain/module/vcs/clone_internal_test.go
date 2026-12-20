package vcs

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"kigumi/internal/base/errors"
	"kigumi/internal/toolchain/module"
)

func testGit(log io.Writer) Git {
	return Git{Look: exec.LookPath, Env: append(os.Environ(), "GIT_ALLOW_PROTOCOL="+Protocols("", false)), Stderr: io.Discard, Log: log}
}

func gitOrSkip(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.email=t@example.com", "-c", "user.name=t"}, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Skipf("git unavailable: %v %s", err, out)
	}
	return strings.TrimSpace(string(out))
}

// repoWithHistory builds a repo with n commits on main and returns its path and HEAD's full hash.
func repoWithHistory(t *testing.T, n int) (string, string) {
	t.Helper()
	repo := filepath.Join(t.TempDir(), "repo")
	os.MkdirAll(repo, 0o755)
	gitOrSkip(t, repo, "init", "--quiet", "--initial-branch=main", ".")
	for i := 0; i < n; i++ {
		os.WriteFile(filepath.Join(repo, "a.txt"), []byte(strings.Repeat("x", i+1)), 0o644)
		gitOrSkip(t, repo, "add", "a.txt")
		gitOrSkip(t, repo, "commit", "--quiet", "-m", "c")
	}
	head := gitOrSkip(t, repo, "rev-parse", "HEAD")
	return repo, head
}

// Unlike cloneCommitFull, shallowFetchCommit must never pull the rest of the repository's history.
func TestShallowFetchCommitIsBounded(t *testing.T) {
	repo, head := repoWithHistory(t, 5)
	tmp := t.TempDir()
	full, err := shallowFetchCommit(testGit(io.Discard), repo, head, tmp)
	if err != nil {
		t.Fatal(err)
	}
	if full != head {
		t.Fatalf("resolved %s, want %s", full, head)
	}
	count := gitOrSkip(t, tmp, "rev-list", "--count", "HEAD")
	if count != "1" {
		t.Errorf("shallowFetchCommit pulled %s commits, want 1", count)
	}
}

// cloneCommit must still resolve the commit, visibly, when the bounded fetch fails.
func TestCloneCommitFallsBackWhenShallowFetchFails(t *testing.T) {
	repo, head := repoWithHistory(t, 3)
	tmp := t.TempDir()
	prev := shallowFetch
	shallowFetch = func(g Git, url, hash, tmp string) (string, error) {
		return "", errors.NewErrf("server does not support fetching an arbitrary commit")
	}
	defer func() { shallowFetch = prev }()
	var out strings.Builder
	full, err := testGit(&out).cloneCommit(repo, head, tmp)
	if err != nil {
		t.Fatal(err)
	}
	if full != head {
		t.Fatalf("resolved %s, want %s", full, head)
	}
	if !strings.Contains(out.String(), "cloning the full history instead") {
		t.Errorf("the fallback to a full clone must be visible:\n%s", out.String())
	}
	if _, err := os.Stat(filepath.Join(tmp, "a.txt")); err != nil {
		t.Fatalf("checkout missing after the fallback: %v", err)
	}
}

// Exercises cloneCommit's whole path (shallow attempt, then checkout) where the shallow attempt is expected to succeed.
func TestCloneCommitSucceedsOnPlainHistory(t *testing.T) {
	repo, head := repoWithHistory(t, 4)
	tmp := t.TempDir()
	os.RemoveAll(tmp)
	os.MkdirAll(tmp, 0o755)
	var out strings.Builder
	full, err := testGit(&out).cloneCommit(repo, head, tmp)
	if err != nil {
		t.Fatal(err)
	}
	if full != head {
		t.Fatalf("resolved %s, want %s", full, head)
	}
	if strings.Contains(out.String(), "cloning the full history instead") {
		t.Errorf("a server that supports a direct commit fetch should not fall back:\n%s", out.String())
	}
	if _, err := os.Stat(filepath.Join(tmp, "a.txt")); err != nil {
		t.Fatalf("checkout missing: %v", err)
	}
}

// git fetches a commit by object id only, so an abbreviated hash goes to the full clone without a failed fetch.
func TestCloneCommitAbbreviatedHashSkipsShallowFetch(t *testing.T) {
	repo, head := repoWithHistory(t, 3)
	prev := shallowFetch
	shallowFetch = func(Git, string, string, string) (string, error) {
		return "", errors.NewErrf("an abbreviated hash must not reach the bounded fetch")
	}
	defer func() { shallowFetch = prev }()
	var out strings.Builder
	full, err := testGit(&out).cloneCommit(repo, head[:12], t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if full != head || out.Len() != 0 {
		t.Fatalf("resolved %s (want %s) with output %q", full, head, out.String())
	}
}

// A pseudo-version is not a tag or branch: Clone must fetch the commit named
// by its revision suffix.
func TestCloneFetchesPseudoVersionCommit(t *testing.T) {
	repo, _ := repoWithHistory(t, 2)
	os.WriteFile(filepath.Join(repo, module.ManifestName), []byte("Module { name: \"example.com/dep\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n"), 0o644)
	gitOrSkip(t, repo, "add", module.ManifestName)
	gitOrSkip(t, repo, "commit", "--quiet", "-m", "module")
	head := gitOrSkip(t, repo, "rev-parse", "HEAD")
	secondsText := gitOrSkip(t, repo, "show", "-s", "--format=%ct", "HEAD")
	seconds, err := strconv.ParseInt(secondsText, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	commit, err := module.ParseFullCommitHex(head)
	if err != nil {
		t.Fatal(err)
	}
	pseudo, err := module.NewPseudoVersion("example.com/dep", nil, time.Unix(seconds, 0).UTC(), commit)
	if err != nil {
		t.Fatal(err)
	}
	r := module.Require{Name: "example.com/dep", Version: pseudo.String(), URL: "file://" + repo}
	dir := filepath.Join(t.TempDir(), "mod", "dep@"+pseudo.String())
	got, err := testGit(io.Discard).Clone(r, dir)
	if err != nil {
		t.Fatalf("clone pseudo-version %s: %v", pseudo, err)
	}
	if got != head {
		t.Fatalf("resolved %s, want %s", got, head)
	}
	if _, err := os.Stat(filepath.Join(dir, module.ManifestName)); err != nil {
		t.Fatalf("cached tree missing manifest: %v", err)
	}
}
