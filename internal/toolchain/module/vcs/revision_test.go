package vcs

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kigumi/internal/toolchain/module"
	"kigumi/internal/toolchain/version"
)

type revisionRepo struct {
	t    *testing.T
	git  Git
	dir  string
	step int
}

func newRevisionRepo(t *testing.T, algorithm string) *revisionRepo {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is unavailable")
	}
	r := &revisionRepo{t: t, git: testGit(io.Discard), dir: filepath.Join(t.TempDir(), "repo")}
	r.git.Env = append(r.git.Env, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com",
		"GIT_AUTHOR_DATE=2020-01-01T00:00:00Z", "GIT_COMMITTER_DATE=2026-12-18T09:00:00+09:00")
	if err := os.MkdirAll(r.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	r.run("init", "--quiet", "--initial-branch=main", "--object-format="+algorithm)
	r.manifest("", "repo")
	return r
}

func (r *revisionRepo) run(args ...string) string {
	r.t.Helper()
	out, err := r.git.run(r.dir, args...)
	if err != nil {
		r.t.Fatalf("git %q: %v: %s", args, err, out)
	}
	return out
}

func (r *revisionRepo) manifest(subdir, name string) []byte {
	r.t.Helper()
	dir := filepath.Join(r.dir, subdir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		r.t.Fatal(err)
	}
	data := []byte(fmt.Sprintf("Module { name: %q }\nToolchain { kigumi: Kigumi { version: %q } }\n", name, ">="+version.Toolchain))
	if err := os.WriteFile(filepath.Join(dir, module.ManifestName), data, 0o644); err != nil {
		r.t.Fatal(err)
	}
	return data
}

func (r *revisionRepo) commit() string {
	r.t.Helper()
	r.step++
	if err := os.WriteFile(filepath.Join(r.dir, "history.txt"), []byte(fmt.Sprint(r.step)), 0o644); err != nil {
		r.t.Fatal(err)
	}
	r.run("add", "--all")
	r.run("commit", "--quiet", "-m", "fixture")
	return r.run("rev-parse", "HEAD")
}

func (r *revisionRepo) require(name, version string) module.Require {
	return module.Require{Name: name, Version: module.TagCommit(version), URL: "file://" + filepath.ToSlash(r.dir)}
}

func (r *revisionRepo) resolve(name, version string) module.ResolvedRevision {
	r.t.Helper()
	got, err := r.git.ResolveRevision(r.require(name, version))
	if err != nil {
		r.t.Fatal(err)
	}
	return got
}

func revisionCode(t *testing.T, err error, code module.RevisionErrorCode) {
	t.Helper()
	var typed *module.RevisionError
	if !errors.As(err, &typed) || typed.Code != code {
		t.Fatalf("error = %v, want %s", err, code)
	}
}

func TestResolveRevisionCanonicalTagAndCommit(t *testing.T) {
	r := newRevisionRepo(t, "sha1")
	manifest := r.manifest("", "repo")
	head := r.commit()
	r.run("tag", "v1.1.0")
	r.run("tag", "-a", "v1.2.0", "-m", "release")
	for _, request := range []string{module.TagCommit(head), "v1.2.0", "v1.1.0"} {
		t.Run(request, func(t *testing.T) {
			r := *r
			r.t = t
			got := r.resolve("repo", request)
			want := "v1.2.0"
			if request == "v1.1.0" {
				want = request
			}
			if got.Version.String() != want || got.Commit.Hex != head || got.Origin != module.RevisionTag || got.Base != nil {
				t.Fatalf("revision = %+v, want %s at %s", got, want, head)
			}
			if got.Time.Format(time.RFC3339) != "2026-12-18T00:00:00Z" {
				t.Fatalf("committer time = %s", got.Time)
			}
			if got.Manifest != module.LockBytesDigest(manifest) || string(got.ManifestData) != string(manifest) {
				t.Fatalf("manifest = %q, %q", got.Manifest, got.ManifestData)
			}
			if got.Request.Version != request || got.Request.Source.Name != "repo" {
				t.Fatalf("request = %+v", got.Request)
			}
		})
	}
}

func TestResolveRevisionModuleTagScope(t *testing.T) {
	for _, tc := range []struct{ name, subdir, tag string }{
		{"repo", "", "v1.2.0"},
		{"repo/ansi", "ansi", "ansi/v0.2.0"},
		{"repo/unicode", "unicode", "unicode/v0.3.0"},
		{"repo/tool/v2", "tool/v2", "tool/v2/v2.1.0"},
		{"repo/v2", "", "v2.4.0"},
	} {
		t.Run(strings.ReplaceAll(tc.name, "/", "_"), func(t *testing.T) {
			r := newRevisionRepo(t, "sha1")
			r.manifest(tc.subdir, tc.name)
			head := r.commit()
			for _, tag := range []string{"v1.9.0", "v3.9.0", "other/v9.9.0", tc.tag} {
				r.run("tag", tag)
			}
			got := r.resolve(tc.name, head)
			want := tc.tag[strings.LastIndex(tc.tag, "/")+1:]
			if tc.name == "repo" {
				want = "v1.9.0"
			}
			if got.Version.String() != want || got.Request.Source.Subdir != tc.subdir {
				t.Fatalf("revision = %+v, want %s in %q", got, want, tc.subdir)
			}
			byTag := r.resolve(tc.name, want)
			if byTag.Commit != got.Commit || !byTag.Version.Equal(got.Version) {
				t.Fatalf("tag resolution = %+v, want %+v", byTag, got)
			}
		})
	}
}

func TestResolveRevisionUsesHighestAncestorTag(t *testing.T) {
	r := newRevisionRepo(t, "sha1")
	base := r.commit()
	r.run("tag", "v1.3.0")
	r.commit()
	r.run("tag", "v1.2.0")
	head := r.commit()
	r.run("switch", "--quiet", "--create", "side", base)
	r.commit()
	r.run("tag", "v1.9.0")
	r.run("switch", "--quiet", "main")
	got := r.resolve("repo", head)
	want := "v1.3.1-0.20261218000000-" + head[:12]
	if got.Version.String() != want || got.Base == nil || got.Base.Tag != "v1.3.0" || got.Base.Commit.Hex != base {
		t.Fatalf("revision = %+v, base = %+v, want %s", got, got.Base, want)
	}
}

func TestResolveRevisionPseudoBases(t *testing.T) {
	for _, tc := range []struct{ tag, prefix string }{
		{"", "v0.0.0-"},
		{"v1.4.0-beta.2", "v1.4.0-beta.2.0."},
		{"v1.4.0", "v1.4.1-0."},
	} {
		name := tc.tag
		if name == "" {
			name = "without_base"
		}
		t.Run(name, func(t *testing.T) {
			r := newRevisionRepo(t, "sha1")
			r.commit()
			if tc.tag != "" {
				r.run("tag", tc.tag)
			}
			head := r.commit()
			got := r.resolve("repo", head)
			want := tc.prefix + "20261218000000-" + head[:12]
			if got.Version.String() != want || got.Origin != module.RevisionPseudo {
				t.Fatalf("revision = %+v, want %s", got, want)
			}
			roundTrip := r.resolve("repo", want)
			if !roundTrip.Version.Equal(got.Version) || roundTrip.Commit != got.Commit {
				t.Fatalf("round trip = %+v, want %+v", roundTrip, got)
			}
		})
	}
}
