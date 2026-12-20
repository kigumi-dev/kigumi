package vcs

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/toolchain/module"
)

func TestRefetchUsesUniquePathsAndCleansUp(t *testing.T) {
	repo, _ := repoWithHistory(t, 2)
	os.WriteFile(filepath.Join(repo, module.ManifestName), []byte("Module { name: \"example.com/dep\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n"), 0o644)
	gitOrSkip(t, repo, "add", ".")
	gitOrSkip(t, repo, "commit", "--quiet", "-m", "module")
	gitOrSkip(t, repo, "tag", "v1.0.0")

	r := module.Require{Name: "example.com/dep", Version: "v1.0.0", URL: "file://" + repo}
	parent := t.TempDir()
	dir := filepath.Join(parent, "dep@v1.0.0")
	g := testGit(io.Discard)
	if _, err := g.Clone(r, dir); err != nil {
		t.Fatalf("initial Clone: %v", err)
	}
	// The old fixed temporary path is unrelated data now: Refetch must use
	// unique paths rather than clearing it.
	legacy := dir + ".refetch-tmp"
	if err := os.MkdirAll(legacy, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "sentinel"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}

	os.WriteFile(filepath.Join(repo, "moved.txt"), []byte("moved"), 0o644)
	gitOrSkip(t, repo, "add", ".")
	gitOrSkip(t, repo, "commit", "--quiet", "-m", "moved")
	gitOrSkip(t, repo, "tag", "-f", "v1.0.0")

	if _, err := g.Refetch(r, dir); err != nil {
		t.Fatalf("Refetch: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "moved.txt")); err != nil {
		t.Fatalf("refetched tree missing moved content: %v", err)
	}
	if _, err := os.Stat(filepath.Join(legacy, "sentinel")); err != nil {
		t.Fatalf("fixed legacy temp path was touched: %v", err)
	}
	entries, err := os.ReadDir(parent)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".dep@v1.0.0.refetch-") || strings.HasPrefix(name, ".dep@v1.0.0.stale-") {
			t.Fatalf("Refetch left staging path %s", name)
		}
	}
}

func TestRemoteTagCommitRejectsPseudoVersion(t *testing.T) {
	r := module.Require{
		Name:    "example.com/dep",
		Version: "v0.0.0-20261123010000-123456789abc",
		URL:     "https://example.com/dep.git",
	}
	if _, err := (Git{}).RemoteTagCommit(r); err == nil || !strings.Contains(err.Error(), "pseudo") {
		t.Fatalf("RemoteTagCommit(pseudo) error = %v", err)
	}
}
