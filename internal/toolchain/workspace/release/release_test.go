package release

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/module/vcs"
)

const fixtureURL = "https://github.com/example/release.git"

func fixtureGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=Test", "-c", "user.email=test@example.com"}, args...)...)
	cmd.Dir = dir
	data, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, data)
	}
	return strings.TrimSpace(string(data))
}

func fixtureWrite(t *testing.T, root, name, data string) {
	t.Helper()
	file := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func fixture(t *testing.T) Options {
	t.Helper()
	root := t.TempDir()
	repo := filepath.Join(root, "source")
	if err := os.Mkdir(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	fixtureGit(t, repo, "init", "-q")
	fixtureWrite(t, repo, "workspace.kg", "Workspace { format: \"1\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\nMember { path: \"lib\" }\nMember { path: \"app\" }\n")
	fixtureWrite(t, repo, "lib/mod.kg", "Module { name: \"github.com/example/release/lib\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n")
	fixtureWrite(t, repo, "lib/lib.kg", "pub fn answer() -> Int { 42 }\n")
	fixtureWrite(t, repo, "app/mod.kg", "Module { name: \"github.com/example/release/app\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\nRequire { name: \"github.com/example/release/lib\", version: \"v0.1.0\", url: \"https://github.com/example/release\" }\n")
	fixtureWrite(t, repo, "app/app.kg", "import {answer} from github.com/example/release/lib\npub fn result() -> Int { answer() }\n")
	fixtureGit(t, repo, "add", ".")
	fixtureGit(t, repo, "commit", "-qm", "candidate")
	commit := fixtureGit(t, repo, "rev-parse", "HEAD")
	remote := filepath.Join(root, "public.git")
	fixtureGit(t, root, "init", "--bare", "-q", remote)
	return Options{Context: context.Background(), Repository: repo, Candidate: commit, Output: filepath.Join(root, "evidence"), Tags: []string{"lib=v0.1.0", "app=v0.1.0"}, Log: io.Discard, Compiler: buildconfig.CompilerOptions{Host: buildconfig.HostTarget(), PathDirs: filepath.SplitList(os.Getenv("PATH")), Cwd: root}, Git: vcs.Git{Look: exec.LookPath, Env: os.Environ(), Transport: map[string]string{fixtureURL: "file://" + remote}}}
}

func TestReleasePlanColdCandidateGraphs(t *testing.T) {
	opts := fixture(t)
	before := fixtureGit(t, opts.Repository, "show-ref", "--head")
	caches := map[string]bool{}
	opts.Validate = func(v Validation) ([]Check, error) {
		if caches[v.Compiler.CacheDir] {
			t.Fatal("cache shared between independent graphs")
		}
		caches[v.Compiler.CacheDir] = true
		if strings.HasPrefix(v.LockPath, filepath.Join(v.Root, "")) {
			t.Fatal("lock inside candidate root")
		}
		if v.Graph.Kind == "consumer" {
			if _, err := os.Stat(filepath.Join(v.Root, "mod.local.kg")); !os.IsNotExist(err) {
				t.Fatal("local override")
			}
		}
		return []Check{{Name: "source tests", Status: "not-run"}}, nil
	}
	plan, err := Run(opts)
	if err == nil || plan.Status != "incomplete" {
		t.Fatalf("unchecked plan: %+v %v", plan, err)
	}
	if len(plan.Graphs) != 5 || len(caches) != 5 {
		t.Fatalf("graphs=%d caches=%d: %v", len(plan.Graphs), len(caches), err)
	}
	for _, g := range plan.Graphs {
		for _, b := range g.Bindings {
			if b.Commit.Hex != opts.Candidate {
				t.Fatalf("noncandidate binding: %+v", b)
			}
		}
		for _, s := range g.Sources {
			if s.Identity.URL != strings.TrimSuffix(fixtureURL, ".git") {
				t.Fatalf("transport changed source identity: %+v", s)
			}
		}
	}
	if after := fixtureGit(t, opts.Repository, "show-ref", "--head"); after != before {
		t.Fatal("original refs changed")
	}
	if out := fixtureGit(t, opts.Repository, "status", "--porcelain"); out != "" {
		t.Fatal(out)
	}
	if _, err := os.Stat(filepath.Join(opts.Output, "plan.json")); err != nil {
		t.Fatal(err)
	}
}

func TestReleasePlanRejectsInvalidCandidates(t *testing.T) {
	cases := []struct {
		name, want string
		edit       func(*testing.T, *Options)
	}{
		{"missing tag", "lib", func(t *testing.T, o *Options) { o.Tags = []string{"app=v0.1.0"} }},
		{"dirty", "uncommitted", func(t *testing.T, o *Options) {
			fixtureWrite(t, o.Repository, "lib/lib.kg", "pub fn answer() -> Int { 7 }\n")
		}},
		{"short hash", "full commit", func(t *testing.T, o *Options) { o.Candidate = o.Candidate[:12] }},
		{"unknown member", "not declared", func(t *testing.T, o *Options) { o.Tags = []string{"missing=v0.1.0"} }},
		{"output inside repository", "outside", func(t *testing.T, o *Options) { o.Output = filepath.Join(o.Repository, "evidence") }},
		{"remote unavailable", "cannot inspect public refs", func(t *testing.T, o *Options) {
			o.Git.Transport[fixtureURL] = "file:///nonexistent/kigumi-release-fixture"
		}},
		{"subdir mismatch", "subdirectory", func(t *testing.T, o *Options) {
			fixtureWrite(t, o.Repository, "lib/mod.kg", "Module { name: \"github.com/example/release/wrong\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n")
			fixtureGit(t, o.Repository, "add", ".")
			fixtureGit(t, o.Repository, "commit", "-qm", "wrong path")
			o.Candidate = fixtureGit(t, o.Repository, "rev-parse", "HEAD")
		}},
		{"moved tag", "moving an existing tag", func(t *testing.T, o *Options) {
			remote := strings.TrimPrefix(o.Git.Transport[fixtureURL], "file://")
			fixtureGit(t, remote, "fetch", "-q", o.Repository, o.Candidate+":refs/tags/lib/v0.1.0")
			fixtureWrite(t, o.Repository, "lib/lib.kg", "pub fn answer() -> Int { 7 }\n")
			fixtureGit(t, o.Repository, "add", ".")
			fixtureGit(t, o.Repository, "commit", "-qm", "next")
			o.Candidate = fixtureGit(t, o.Repository, "rev-parse", "HEAD")
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			o := fixture(t)
			tc.edit(t, &o)
			p, err := Run(o)
			if err == nil || !strings.Contains(err.Error(), tc.want) || p.Status == "complete" {
				t.Fatalf("want %s: %v %+v", tc.want, err, p)
			}
		})
	}
}

func TestReleasePlanDetectsCandidateMutation(t *testing.T) {
	o := fixture(t)
	o.Validate = func(v Validation) ([]Check, error) {
		if v.Graph.Kind == "root" {
			fixtureWrite(t, v.Root, "changed.kg", "const n = 1\n")
		}
		return []Check{{Name: "check", Status: "not-run"}}, nil
	}
	p, err := Run(o)
	if err == nil || !strings.Contains(err.Error(), "source changed") || p.Status == "complete" {
		t.Fatalf("%v %+v", err, p)
	}
}

func TestReleasePlanDoesNotUseLocalOrVendor(t *testing.T) {
	o := fixture(t)
	fixtureWrite(t, o.Repository, "app/mod.local.kg", "Replace { name: \"github.com/example/release/lib\", path: \"../lib\" }\n")
	fixtureWrite(t, o.Repository, "app/vendor/vendor.kg", "invalid vendor metadata\n")
	fixtureGit(t, o.Repository, "add", ".")
	fixtureGit(t, o.Repository, "commit", "-qm", "local metadata")
	o.Candidate = fixtureGit(t, o.Repository, "rev-parse", "HEAD")
	o.Tags = []string{"app=v0.1.0"}
	p, err := Run(o)
	if err == nil || len(p.Graphs) != 0 {
		t.Fatalf("local metadata hid missing public version: %v %+v", err, p)
	}
	if !strings.Contains(fmt.Sprint(err), "lib") {
		t.Fatal(err)
	}
}

func TestReleasePlanAcceptsExistingAnnotatedCandidateTag(t *testing.T) {
	o := fixture(t)
	remote := strings.TrimPrefix(o.Git.Transport[fixtureURL], "file://")
	fixtureGit(t, remote, "fetch", "-q", o.Repository, o.Candidate+":refs/heads/published")
	fixtureGit(t, remote, "tag", "-am", "published", "lib/v0.1.0", o.Candidate)
	p, err := Run(o)
	if err == nil || len(p.Graphs) != 5 || p.Status != "incomplete" {
		t.Fatalf("existing candidate tag: %v %+v", err, p)
	}
	found := false
	for _, target := range p.Targets {
		if target.Member == "lib" {
			found = target.Previous == o.Candidate
		}
	}
	if !found {
		t.Fatalf("annotated tag was not peeled: %+v", p.Targets)
	}
}
