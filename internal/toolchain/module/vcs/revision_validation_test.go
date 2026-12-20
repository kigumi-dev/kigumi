package vcs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/toolchain/module"
)

func TestResolveRevisionPseudoEvidenceSurvivesNewTags(t *testing.T) {
	for _, withBase := range []bool{false, true} {
		t.Run(map[bool]string{false: "without_base", true: "with_base"}[withBase], func(t *testing.T) {
			r := newRevisionRepo(t, "sha1")
			ancestor := r.commit()
			if withBase {
				r.run("tag", "v1.2.0")
			}
			head := r.commit()
			before := r.resolve("repo", head)
			r.run("tag", "v1.5.0", ancestor)
			r.run("tag", "v1.6.0", head)
			after := r.resolve("repo", before.Version.String())
			if !after.Version.Equal(before.Version) || after.Commit != before.Commit {
				t.Fatalf("new tags changed pseudo-version: %+v to %+v", before, after)
			}
			if (before.Base == nil) != (after.Base == nil) || before.Base != nil && *before.Base != *after.Base {
				t.Fatalf("new tags changed evidence: %+v to %+v", before.Base, after.Base)
			}
			if got := r.resolve("repo", head).Version.String(); got != "v1.6.0" {
				t.Fatalf("new hash request = %s, want v1.6.0", got)
			}
		})
	}
}

func TestResolveRevisionBuildMetadataTags(t *testing.T) {
	r := newRevisionRepo(t, "sha1")
	first := r.commit()
	r.run("tag", "v1.2.3+one")
	r.run("tag", "v1.2.3")
	second := r.commit()
	r.run("tag", "v1.2.3+two")
	got := r.resolve("repo", "v1.2.3+one")
	if got.Version.String() != "v1.2.3" || got.Commit.Hex != first {
		t.Fatalf("equal canonical tag = %+v", got)
	}
	got = r.resolve("repo", "v1.2.3+two")
	want := "v1.2.4-0.20261218000000-" + second[:12]
	if got.Version.String() != want || got.Base == nil || got.Base.Tag != "v1.2.3+two" || got.Base.Commit.Hex != second {
		t.Fatalf("distinct build tag = %+v, base %+v, want %s", got, got.Base, want)
	}
	roundTrip := r.resolve("repo", want)
	if roundTrip.Commit != got.Commit || !roundTrip.Version.Equal(got.Version) {
		t.Fatalf("build tag pseudo round trip = %+v, want %+v", roundTrip, got)
	}
}

func TestResolveRevisionBuildMetadataWithoutCanonicalTag(t *testing.T) {
	r := newRevisionRepo(t, "sha1")
	first := r.commit()
	r.run("tag", "v1.2.3+one")
	second := r.commit()
	r.run("tag", "v1.2.3+two")
	one := r.resolve("repo", "v1.2.3+one")
	two := r.resolve("repo", "v1.2.3+two")
	if one.Version.Equal(two.Version) || one.Commit.Hex != first || two.Commit.Hex != second || one.Origin != module.RevisionPseudo || two.Origin != module.RevisionPseudo {
		t.Fatalf("distinct build tags collapsed: %+v, %+v", one, two)
	}
}

func TestResolveRevisionRejectsInvalidPseudoEvidence(t *testing.T) {
	r := newRevisionRepo(t, "sha1")
	r.commit()
	r.run("tag", "v1.2.0")
	head := r.commit()
	r.run("tag", "v1.3.0")
	for _, tc := range []struct {
		name, version string
		code          module.RevisionErrorCode
	}{
		{"wrong_time", "v1.2.1-0.20261218000001-" + head[:12], module.ErrRevisionPseudoTime},
		{"missing_base", "v1.1.1-0.20261218000000-" + head[:12], module.ErrRevisionPseudoBase},
		{"self_base", "v1.3.1-0.20261218000000-" + head[:12], module.ErrRevisionPseudoBase},
		{"build_metadata", "v1.2.1-0.20261218000000-" + head[:12] + "+build", module.ErrRevisionSyntax},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := r.git.ResolveRevision(r.require("repo", tc.version))
			revisionCode(t, err, tc.code)
		})
	}
}

func TestResolveRevisionIgnoresPseudoShapedTags(t *testing.T) {
	r := newRevisionRepo(t, "sha1")
	first := r.commit()
	r.run("tag", "v1.9.1-0.20261218000000-"+first[:12])
	head := r.commit()
	got := r.resolve("repo", head)
	want := "v0.0.0-20261218000000-" + head[:12]
	if got.Version.String() != want || got.Base != nil {
		t.Fatalf("pseudo-shaped tag became evidence: %+v, base %+v", got, got.Base)
	}
}

func TestResolveRevisionRejectsUnrelatedBase(t *testing.T) {
	r := newRevisionRepo(t, "sha1")
	ancestor := r.commit()
	head := r.commit()
	r.run("switch", "--quiet", "--create", "side", ancestor)
	r.commit()
	r.run("tag", "v1.2.0")
	r.run("switch", "--quiet", "main")
	_, err := r.git.ResolveRevision(r.require("repo", "v1.2.1-0.20261218000000-"+head[:12]))
	revisionCode(t, err, module.ErrRevisionPseudoBase)
}

func TestResolveRevisionRejectsShallowHistory(t *testing.T) {
	r := newRevisionRepo(t, "sha1")
	r.commit()
	head := r.commit()
	shallow := filepath.Join(t.TempDir(), "shallow")
	r.run("clone", "--quiet", "--depth=1", "file://"+r.dir, shallow)
	request := r.require("repo", head)
	parsed, err := module.NewRevisionRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	_, err = r.git.resolveRevisionIn(shallow, "", request, parsed)
	revisionCode(t, err, module.ErrRevisionSource)
}

func TestResolveRevisionRejectsUnreachableCommit(t *testing.T) {
	r := newRevisionRepo(t, "sha1")
	r.commit()
	orphan := r.run("commit-tree", "HEAD^{tree}", "-m", "unreachable")
	request := r.require("repo", orphan)
	parsed, err := module.NewRevisionRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	_, err = r.git.resolveRevisionIn(r.dir, "", request, parsed)
	revisionCode(t, err, module.ErrRevisionSource)
}

func TestResolveRevisionRequiresActualTag(t *testing.T) {
	r := newRevisionRepo(t, "sha1")
	r.commit()
	r.run("branch", "v1.2.0")
	_, err := r.git.ResolveRevision(r.require("repo", "v1.2.0"))
	revisionCode(t, err, module.ErrRevisionHash)
}

func TestResolveRevisionManifestIdentity(t *testing.T) {
	for _, name := range []string{"wrong", "missing"} {
		t.Run(name, func(t *testing.T) {
			r := newRevisionRepo(t, "sha1")
			if name == "missing" {
				if err := os.Remove(filepath.Join(r.dir, module.ManifestName)); err != nil {
					t.Fatal(err)
				}
			} else {
				r.manifest("", "other")
			}
			head := r.commit()
			_, err := r.git.ResolveRevision(r.require("repo", head))
			revisionCode(t, err, module.ErrRevisionSource)
		})
	}
}

func TestResolveRevisionSHA256(t *testing.T) {
	r := newRevisionRepo(t, "sha256")
	head := r.commit()
	got := r.resolve("repo", head)
	if got.Commit.Algorithm != module.CommitSHA256 || got.Commit.Hex != head || len(got.Commit.Hex) != 64 {
		t.Fatalf("commit = %+v", got.Commit)
	}
	if !strings.HasSuffix(got.Version.String(), "-"+head[:12]) {
		t.Fatalf("pseudo-version = %s", got.Version)
	}
	for _, version := range []string{module.TagCommit(head), got.Version.String()} {
		if other := r.resolve("repo", version); other.Commit != got.Commit || !other.Version.Equal(got.Version) {
			t.Fatalf("SHA-256 %s = %+v, want %+v", version, other, got)
		}
	}
}

func TestResolveRevisionNestedMajorPseudoBase(t *testing.T) {
	r := newRevisionRepo(t, "sha1")
	r.manifest("tool/v2", "repo/tool/v2")
	base := r.commit()
	r.run("tag", "tool/v2/v2.1.0")
	r.run("tag", "v1.9.0")
	head := r.commit()
	got := r.resolve("repo/tool/v2", head)
	want := "v2.1.1-0.20261218000000-" + head[:12]
	if got.Version.String() != want || got.Base == nil || got.Base.Tag != "v2.1.0" || got.Base.Commit.Hex != base {
		t.Fatalf("revision = %+v, base %+v, want %s", got, got.Base, want)
	}
	if roundTrip := r.resolve("repo/tool/v2", want); !roundTrip.Version.Equal(got.Version) || roundTrip.Commit != got.Commit {
		t.Fatalf("nested pseudo-version = %+v, want %+v", roundTrip, got)
	}
}

func TestResolveRevisionPseudoPrefixIgnoresBranchName(t *testing.T) {
	r := newRevisionRepo(t, "sha1")
	first := r.commit()
	head := r.commit()
	r.run("branch", first[:12], head)
	version := "v0.0.0-20261218000000-" + first[:12]
	got := r.resolve("repo", version)
	if got.Commit.Hex != first {
		t.Fatalf("branch shadowed commit prefix: %s, want %s", got.Commit.Hex, first)
	}
}
