package workspace_test

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/cli/clitest"
	"kigumi/internal/toolchain/driver"
	releaseplan "kigumi/internal/toolchain/workspace/release"
)

func TestWorkspaceReleaseCandidateRunsIsolatedConsumers(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "repository")
	if err := os.Mkdir(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	clitest.Git(t, repo, "init", "-q")
	workspaceWrite(t, repo, "workspace.kg", "Workspace { format: \"1\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\nMember { path: \"lib\" }\n")
	workspaceWrite(t, repo, "lib/mod.kg", string(clitest.Manifest("github.com/example/release/lib", "Source { c: \"native.c\" }\n")))
	workspaceWrite(t, repo, "lib/native.c", "int release_fixture_value(void) { return 7; }\n")
	workspaceWrite(t, repo, "lib/lib.kg", "pub fn answer() -> Int { 42 }\n")
	workspaceWrite(t, repo, "lib/lib_test.kg", "import test from std/test\ntest \"answer\" { test.expectEq(answer(),42)? }\ntest \"answer twice\" { test.expectEq(answer()+answer(),84)? }\n")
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
			if !ok || events["total"] != float64(2) || events["passed"] != float64(2) {
				t.Fatalf("source test did not execute: %+v", c)
			}
			if c.Name == "source tests native" {
				checkReleaseNativeBuildEvidence(t, filepath.Join(outDir, c.Graph), events)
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

func checkReleaseNativeBuildEvidence(t *testing.T, dir string, summary map[string]any) {
	t.Helper()
	file, ok := summary["nativeBuilds"].(string)
	if !ok || file != "tests-native-builds.jsonl" || summary["nativeBuildCount"] != float64(2) {
		t.Fatalf("missing native evidence summary: %v", summary)
	}
	builds, err := os.Open(filepath.Join(dir, file))
	if err != nil {
		t.Fatal(err)
	}
	defer builds.Close()
	byID := map[string]driver.NativeTestBuildEvidence{}
	scan := bufio.NewScanner(builds)
	for scan.Scan() {
		var e driver.NativeTestBuildEvidence
		if err := json.Unmarshal(scan.Bytes(), &e); err != nil {
			t.Fatal(err)
		}
		if e.ID == "" || byID[e.ID].ID != "" || e.Fingerprint.RuntimeAbi == "" || e.Fingerprint.NativeDigest == "" || len(e.Build.NativeInputs) == 0 {
			t.Fatalf("incomplete native evidence: %+v", e)
		}
		foundSource := false
		for _, input := range e.Build.NativeInputs {
			if input.Kind != "c" {
				continue
			}
			for _, content := range input.Inputs {
				if filepath.Base(content.Path) == "native.c" && content.Digest != "" {
					foundSource = true
				}
			}
		}
		if !foundSource {
			t.Fatalf("native source digest is missing: %+v", e.Build.NativeInputs)
		}
		byID[e.ID] = e
	}
	if err := scan.Err(); err != nil {
		t.Fatal(err)
	}
	log, err := os.Open(filepath.Join(dir, "tests-native.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	scan = bufio.NewScanner(log)
	passed := map[string]bool{}
	for scan.Scan() {
		var e struct {
			Type, ID, File string
			Line, Passed   int
		}
		if err := json.Unmarshal(scan.Bytes(), &e); err != nil {
			t.Fatal(err)
		}
		if e.Type == "testPass" {
			build, ok := byID[e.ID]
			if !ok || build.File != e.File || build.Line != e.Line || passed[e.ID] {
				t.Fatalf("test/build correspondence: %+v %+v", e, build)
			}
			passed[e.ID] = true
		}
		if e.Type == "suiteEnd" && e.Passed != len(byID) {
			t.Fatalf("build count differs from suite summary: %+v", e)
		}
	}
	if err := scan.Err(); err != nil {
		t.Fatal(err)
	}
	if len(passed) != 2 || len(byID) != 2 {
		t.Fatalf("missing executed builds: passed=%v builds=%v", passed, byID)
	}
}
