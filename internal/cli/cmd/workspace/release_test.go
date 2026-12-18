package workspace_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/cli/clitest"
	releaseplan "kigumi/internal/toolchain/workspace/release"
)

func TestWorkspaceReleaseCandidateRunsIsolatedConsumers(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "repository")
	if err := os.Mkdir(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	clitest.Git(t, repo, "init", "-q")
	workspaceWrite(t, repo, "workspace.kg", "Workspace { format: \"1\" }\nMember { path: \"lib\" }\n")
	workspaceWrite(t, repo, "lib/mod.kg", string(clitest.Manifest("github.com/example/release/lib", "")))
	workspaceWrite(t, repo, "lib/lib.kg", "pub fn answer() -> Int { 42 }\n")
	workspaceWrite(t, repo, "lib/lib_test.kg", "import test from std/test\ntest \"answer\" { test.expectEq(answer(),42)? }\n")
	clitest.Git(t, repo, "add", ".")
	clitest.Git(t, repo, "commit", "-qm", "candidate")
	candidate := clitest.Git(t, repo, "rev-parse", "HEAD")
	remote := filepath.Join(root, "public.git")
	clitest.Git(t, root, "init", "--bare", "-q", remote)
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url.file://"+remote+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", "https://github.com/example/release.git")
	std, err := filepath.Abs("../../../../std")
	if err != nil {
		t.Fatal(err)
	}
	outDir := filepath.Join(root, "evidence")
	out := workspaceOK(t, "--std", std, "workspace", "release", "--plan", "--candidate", candidate, "--tag", "lib=v0.1.0", "--output", outDir, "-C", repo, "--json")
	var p releaseplan.Plan
	if err = json.Unmarshal([]byte(out), &p); err != nil {
		t.Fatal(err)
	}
	if p.Status != "complete" || len(p.Graphs) != 2 {
		t.Fatalf("%s", out)
	}
	names := map[string]bool{}
	for _, c := range p.Checks {
		names[c.Name] = c.Status == "passed"
		if strings.HasPrefix(c.Name, "source tests ") {
			events, ok := c.Evidence.(map[string]any)
			if !ok || events["total"] != float64(1) || events["passed"] != float64(1) {
				t.Fatalf("source test did not execute: %+v", c)
			}
		}
	}
	for _, name := range []string{"source tests vm", "source tests native", "consumer imports", "consumer VM smoke", "consumer native smoke"} {
		if !names[name] {
			t.Fatalf("missing successful %s: %s", name, out)
		}
	}
	smoke, err := os.ReadFile(filepath.Join(outDir, "consumer-0", "consumer", "smoke.kg"))
	if err != nil || !strings.Contains(string(smoke), "from github.com/example/release/lib") {
		t.Fatalf("empty import smoke: %q %v", smoke, err)
	}
	if got := clitest.Git(t, repo, "tag", "--list"); got != "" {
		t.Fatalf("source tags changed: %s", got)
	}
	if got := clitest.Git(t, repo, "status", "--porcelain"); got != "" {
		t.Fatalf("candidate files changed: %s", got)
	}

	code, cross, _ := clitest.Execute(t, "--std", std, "--target", "aarch64-linux-gnu", "workspace", "release", "--plan", "--candidate", candidate, "--tag", "lib=v0.1.0", "--output", filepath.Join(root, "cross-evidence"), "-C", repo, "--json")
	var crossPlan releaseplan.Plan
	if err = json.Unmarshal([]byte(cross), &crossPlan); err != nil {
		t.Fatal(err)
	}
	if code == 0 || crossPlan.Status != "incomplete" {
		t.Fatalf("unexecuted target: %d %s", code, cross)
	}
	workspaceWrite(t, repo, "lib/lib.kg", "pub fn answer() -> Int { \"wrong type\" }\n")
	clitest.Git(t, repo, "add", ".")
	clitest.Git(t, repo, "commit", "-qm", "changed candidate")
	changed := clitest.Git(t, repo, "rev-parse", "HEAD")
	code, failed, _ := clitest.Execute(t, "--std", std, "workspace", "release", "--plan", "--candidate", changed, "--tag", "lib=v0.1.0", "--output", filepath.Join(root, "changed-evidence"), "-C", repo, "--json")
	var failedPlan releaseplan.Plan
	if err = json.Unmarshal([]byte(failed), &failedPlan); err != nil {
		t.Fatal(err)
	}
	if code == 0 || failedPlan.Status != "failed" || failedPlan.Candidate == p.Candidate {
		t.Fatalf("changed source reused prior result: %d %s", code, failed)
	}
	prior, err := os.ReadFile(filepath.Join(outDir, "plan.json"))
	if err != nil {
		t.Fatal(err)
	}
	var priorPlan releaseplan.Plan
	if err = json.Unmarshal(prior, &priorPlan); err != nil {
		t.Fatal(err)
	}
	if priorPlan.Candidate != candidate || priorPlan.Status != "complete" {
		t.Fatal("prior evidence overwritten")
	}
}

func TestWorkspaceReleaseNeedsPlan(t *testing.T) {
	code, _, errOut := clitest.Execute(t, "workspace", "release")
	if code == 0 || !strings.Contains(errOut, "requires --plan") {
		t.Fatalf("%d %s", code, errOut)
	}
}
