package main

import (
	"archive/tar"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestToolchainManifestExistingReleaseArchives(t *testing.T) {
	dir := t.TempDir()
	root := versionRoot(t)
	targets := filepath.Join(dir, "targets.txt")
	writeFile(t, targets, "linux/amd64\nwindows/arm64\n")
	for _, target := range []Target{{"linux", "amd64"}, {"windows", "arm64"}} {
		archiveFixture(t, filepath.Join(dir, "kigumi_0.1.0_"+target.AssetSuffix()+".tar.gz"),
			tar.Header{Name: target.BinaryName(), Mode: 0o755, Typeflag: tar.TypeReg, Size: 37})
	}
	manifest := filepath.Join(dir, "toolchain-manifest.json")
	base := "https://github.com/kigumi-dev/kigumi/releases/download/" + testTag
	if err := runToolchainManifest([]string{"--dir", dir, "--root", root, "--out", manifest,
		"--commit", testCommit, "--commit-time", testIdentity.CommitTime, "--tag", testTag,
		"--targets-file", targets, "--release-base-url", base}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	var m toolchainManifest
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	if len(m.Assets) != 2 || m.Tag != testTag {
		t.Fatalf("manifest: %+v", m)
	}
	for i, target := range []Target{{"linux", "amd64"}, {"windows", "arm64"}} {
		asset := m.Assets[i]
		name := "kigumi_0.1.0_" + target.AssetSuffix() + ".tar.gz"
		sum, size, err := hashFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if asset.Name != testIdentity.asset(target) || asset.URL != base+"/"+name || asset.SHA256 != mustSHA256SRI(sum) || asset.Size != size || asset.UnpackedSize != 37 {
			t.Fatalf("archive mapping: %+v", asset)
		}
		if _, err := os.Stat(filepath.Join(dir, asset.Name)); !os.IsNotExist(err) {
			t.Fatalf("unexpected duplicate build-named archive: %v", err)
		}
	}
	if _, err := manifestIndexEntry(data, base+"/toolchain-manifest.json"); err != nil {
		t.Fatal(err)
	}
	m.Assets[0].URL = "http://example.com/archive"
	data, _ = json.Marshal(m)
	if _, err := manifestIndexEntry(data, base+"/toolchain-manifest.json"); err == nil {
		t.Fatal("accepted an HTTP binary URL")
	}
}

func TestToolchainReleaseURLRequirements(t *testing.T) {
	for name, tc := range map[string]struct{ base, tag string }{
		"tag required": {"https://example.com/release", ""},
		"http":         {"http://example.com/release", testTag},
		"credentials":  {"https://user:pass@example.com/release", testTag},
		"fragment":     {"https://example.com/release#part", testTag},
		"query":        {"https://example.com/release?token=value", testTag},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := makeToolchainManifestAt(t.TempDir(), testIdentity, tc.tag, []Target{{"linux", "amd64"}}, tc.base); err == nil {
				t.Fatal("accepted invalid release URL options")
			}
		})
	}
}

func TestToolchainIndexVerifiesTaggedSource(t *testing.T) {
	t.Setenv("GIT_AUTHOR_DATE", testIdentity.CommitTime)
	t.Setenv("GIT_COMMITTER_DATE", testIdentity.CommitTime)
	root := sourceFixture(t, "")
	identity, err := sourceIdentity(root)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	target := Target{"linux", "amd64"}
	archiveFixture(t, filepath.Join(dir, identity.asset(target)), tar.Header{Name: "kigumi", Typeflag: tar.TypeReg, Size: 8})
	m, err := makeToolchainManifest(dir, identity, testTag, []Target{target})
	if err != nil {
		t.Fatal(err)
	}
	if m.FormatVersion != 3 {
		t.Fatalf("manifest formatVersion = %d, want 3", m.FormatVersion)
	}
	manifest, out := filepath.Join(dir, "manifest.json"), filepath.Join(dir, "index.json")
	args := []string{"--manifest", manifest, "--manifest-url", "https://example.com/manifest.json", "--source-root", root, "--out", out}
	if err := writeJSONAtomic(manifest, m); err != nil {
		t.Fatal(err)
	}
	if err := runToolchainIndex(args); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(out)
	for name, mutate := range map[string]func(*toolchainManifest){
		"commit": func(m *toolchainManifest) {
			m.Commit = mustCommitSRI(strings.Repeat("f", 40))
			m.Assets[0].Name = m.asset(target)
		},
		"time":   func(m *toolchainManifest) { m.CommitTime = "2026-12-16T10:11:12Z"; m.Assets[0].Name = m.asset(target) },
		"compat": func(m *toolchainManifest) { m.Compat = "0.2" },
		"tag":    func(m *toolchainManifest) { m.Tag = "v0.2.0" },
	} {
		t.Run(name, func(t *testing.T) {
			changed := m
			changed.Assets = append([]toolchainAsset{}, m.Assets...)
			mutate(&changed)
			if err := writeJSONAtomic(manifest, changed); err != nil {
				t.Fatal(err)
			}
			if err := runToolchainIndex(args); err == nil || !strings.Contains(err.Error(), "tagged source") {
				t.Fatalf("identity validation: %v", err)
			}
			after, _ := os.ReadFile(out)
			if string(after) != string(before) {
				t.Fatal("changed output after identity mismatch")
			}
		})
	}
}
