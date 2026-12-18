package driver

import (
	"path/filepath"
	"testing"

	"kigumi/internal/toolchain/workspace"
)

func TestWorkspaceResolutionCacheIdentity(t *testing.T) {
	a := &Module{opts: LoadOptions{Workspace: &workspace.Resolved{Context: &workspace.ResolutionContext{Root: "/one"}, Digest: "graph-a"}}}
	b := &Module{opts: LoadOptions{Workspace: &workspace.Resolved{Context: &workspace.ResolutionContext{Root: "/two"}, Digest: "graph-a"}}}
	if a.cacheEnv() != b.cacheEnv() {
		t.Fatal("portable package identity includes the workspace location")
	}
	if a.loadOptions().Workspace != a.opts.Workspace {
		t.Fatal("reload lost the workspace context")
	}
	b.opts.Workspace.Digest = "graph-b"
	if a.cacheEnv() == b.cacheEnv() {
		t.Fatal("package identity ignored the resolution graph")
	}
	b.opts.Workspace = nil
	if a.cacheEnv() == b.cacheEnv() {
		t.Fatal("workspace and standalone module package identities overlap")
	}
}

func TestWorkspaceActionCacheSeparatesResolution(t *testing.T) {
	r := newToolRun(t, "1")
	run := func(resolution string) {
		t.Helper()
		cache := newActionCache(filepath.Join(r.outDir, actionCacheDirName))
		cache.resolution = resolution
		if err := runToolStep(r.rg, 0, r.filePath, r.opts, r.outDir, cache, &r.stderr); err != nil {
			t.Fatal(err)
		}
	}
	run("workspace:a")
	run("workspace:a")
	if got := r.runs(t); got != 1 {
		t.Fatalf("unchanged graph executed %d times", got)
	}
	run("module")
	run("workspace:b")
	if got := r.runs(t); got != 3 {
		t.Fatalf("changed modes/graphs executed %d times", got)
	}
}
