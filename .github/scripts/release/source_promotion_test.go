package main

import (
	"archive/tar"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func sourceBuild() toolchainIndexEntry {
	return toolchainIndexEntry{toolchainIdentity: testIdentity, Source: &toolchainSource{Repository: toolchainRepository}}
}

func binaryBuild() toolchainIndexEntry {
	return toolchainIndexEntry{toolchainIdentity: testIdentity, Tag: testTag, ManifestURL: "https://example.com/manifest.json", ManifestSHA256: SHA256Digest([]byte("manifest")), Platforms: []string{"linux_amd64"}}
}

func TestSourceIndexBinaryPromotion(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		first, second := sourceBuild(), binaryBuild()
		if reverse {
			first, second = second, first
		}
		index := toolchainIndex{FormatVersion: 3, Builds: []toolchainIndexEntry{first}}
		got, err := addToolchainBuild(index, second)
		if err != nil || len(got.Builds) != 1 || !reflect.DeepEqual(got.Builds[0], binaryBuild()) || got.FormatVersion != 3 {
			t.Fatalf("promotion reverse=%t: %+v, %v", reverse, got, err)
		}
	}
	for _, version := range []int{0, 1, 2, 4} {
		if _, err := addToolchainBuild(toolchainIndex{FormatVersion: version, Builds: []toolchainIndexEntry{binaryBuild()}}, sourceBuild()); err == nil {
			t.Fatalf("accepted index formatVersion %d", version)
		}
	}
}

func TestSourceIndexMixedVersionAndOrder(t *testing.T) {
	binary := binaryBuild()
	binary.CommitTime = "2026-12-14T00:00:00Z"
	binary.Commit = mustCommitSRI(strings.Repeat("f", 40))
	index, err := addToolchainBuild(toolchainIndex{FormatVersion: 3, Builds: []toolchainIndexEntry{binary}}, sourceBuild())
	if err != nil || index.FormatVersion != 3 || len(index.Builds) != 2 || index.Builds[0].Source == nil {
		t.Fatalf("mixed order: %+v, %v", index, err)
	}
	conflict := sourceBuild()
	conflict.Compat = "0.2"
	if _, err := addToolchainBuild(toolchainIndex{FormatVersion: 3, Builds: []toolchainIndexEntry{binaryBuild()}}, conflict); err == nil {
		t.Fatal("accepted conflicting source identity")
	}
}

func TestSourceIndexRejectsMixedFields(t *testing.T) {
	for _, change := range []func(*toolchainIndexEntry){
		func(e *toolchainIndexEntry) { e.Source.Repository = "https://example.com/kigumi.git" },
		func(e *toolchainIndexEntry) { e.Tag = "v0.1.0" },
		func(e *toolchainIndexEntry) { e.ManifestURL = "https://example.com/m.json" },
		func(e *toolchainIndexEntry) { e.ManifestSHA256 = SHA256Digest([]byte("manifest")) },
		func(e *toolchainIndexEntry) { e.Platforms = []string{"linux_amd64"} },
	} {
		entry := sourceBuild()
		change(&entry)
		if err := entry.validate(); err == nil {
			t.Fatal("accepted invalid source entry")
		}
	}
}

func TestToolchainIndexMigratesLegacyFormats(t *testing.T) {
	digestHex := strings.Repeat("ab", 32)
	legacyBinary := `{"commit":"` + testCommit + `","commitTime":"` + testIdentity.CommitTime + `","compat":"0.1","tag":"` + testTag + `","manifestUrl":"https://example.com/manifest.json","manifestSha256":"` + digestHex + `","platforms":["linux_amd64"]}`
	legacySource := `{"commit":"` + testCommit + `","commitTime":"` + testIdentity.CommitTime + `","compat":"0.1","source":{"repository":"` + toolchainRepository + `"}}`
	expectedBinary := toolchainIndexEntry{
		toolchainIdentity: testIdentity,
		Tag:               testTag,
		ManifestURL:       "https://example.com/manifest.json",
		ManifestSHA256:    mustSHA256SRI(digestHex),
		Platforms:         []string{"linux_amd64"},
	}
	for name, tc := range map[string]struct {
		data string
		want []toolchainIndexEntry
	}{
		"empty v1":  {`{"formatVersion":1,"builds":[]}`, []toolchainIndexEntry{}},
		"v1 binary": {`{"formatVersion":1,"builds":[` + legacyBinary + `]}`, []toolchainIndexEntry{expectedBinary}},
		"v2 source": {`{"formatVersion":2,"builds":[` + legacySource + `]}`, []toolchainIndexEntry{sourceBuild()}},
	} {
		t.Run(name, func(t *testing.T) {
			index, err := parseToolchainIndex([]byte(tc.data))
			if err != nil {
				t.Fatal(err)
			}
			if index.FormatVersion != 3 || !reflect.DeepEqual(index.Builds, tc.want) {
				t.Fatalf("migrated index: %+v, want %+v", index, tc.want)
			}
		})
	}
	for name, data := range map[string]string{
		"missing version":      `{"builds":[]}`,
		"unknown version":      `{"formatVersion":4,"builds":[]}`,
		"v1 source":            `{"formatVersion":1,"builds":[` + legacySource + `]}`,
		"uppercase commit":     `{"formatVersion":1,"builds":[` + strings.Replace(legacyBinary, testCommit, strings.ToUpper(testCommit), 1) + `]}`,
		"sha256 legacy commit": `{"formatVersion":1,"builds":[` + strings.Replace(legacyBinary, testCommit, strings.Repeat("ab", 32), 1) + `]}`,
		"uppercase digest":     `{"formatVersion":1,"builds":[` + strings.Replace(legacyBinary, digestHex, strings.ToUpper(digestHex), 1) + `]}`,
		"missing digest":       `{"formatVersion":1,"builds":[{"commit":"` + testCommit + `","commitTime":"` + testIdentity.CommitTime + `","compat":"0.1","tag":"` + testTag + `","manifestUrl":"https://example.com/manifest.json","platforms":["linux_amd64"]}]}`,
		"source binary fields": `{"formatVersion":2,"builds":[{"commit":"` + testCommit + `","commitTime":"` + testIdentity.CommitTime + `","compat":"0.1","source":{"repository":"` + toolchainRepository + `"},"tag":"` + testTag + `"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := parseToolchainIndex([]byte(data)); err == nil {
				t.Fatalf("accepted invalid legacy index: %s", data)
			}
		})
	}
}

func TestSourceIndexPromotesManifestProducer(t *testing.T) {
	dir := t.TempDir()
	target := Target{"linux", "amd64"}
	archiveFixture(t, filepath.Join(dir, testIdentity.asset(target)), tar.Header{Name: "kigumi", Typeflag: tar.TypeReg, Size: 8})
	m, err := makeToolchainManifest(dir, testIdentity, testTag, []Target{target})
	if err != nil {
		t.Fatal(err)
	}
	manifest, index := filepath.Join(dir, "manifest.json"), filepath.Join(dir, "index.json")
	if err := writeJSONAtomic(manifest, m); err != nil {
		t.Fatal(err)
	}
	if err := writeJSONAtomic(index, toolchainIndex{FormatVersion: 3, Builds: []toolchainIndexEntry{sourceBuild()}}); err != nil {
		t.Fatal(err)
	}
	if err := runToolchainIndex([]string{"--manifest", manifest, "--manifest-url", "https://example.com/manifest.json", "--previous", index, "--out", index}); err != nil {
		t.Fatal(err)
	}
	got, err := readToolchainIndex(index)
	if err != nil || got.FormatVersion != 3 || len(got.Builds) != 1 || got.Builds[0].Source != nil || got.Builds[0].Tag != testTag {
		t.Fatalf("manifest promotion: %+v, %v", got, err)
	}
	data, err := os.ReadFile(index)
	if err != nil || strings.Contains(string(data), `"source"`) {
		t.Fatalf("kept source entry: %s, %v", data, err)
	}
}
