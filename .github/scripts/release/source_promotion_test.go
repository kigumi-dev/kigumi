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
	return toolchainIndexEntry{toolchainIdentity: testIdentity, Tag: testTag, ManifestURL: "https://example.com/manifest.json", ManifestSHA256: strings.Repeat("0", 64), Platforms: []string{"linux_amd64"}}
}

func TestSourceIndexBinaryPromotion(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		first, second := sourceBuild(), binaryBuild()
		if reverse {
			first, second = second, first
		}
		index := toolchainIndex{FormatVersion: 2, Builds: []toolchainIndexEntry{first}}
		got, err := addToolchainBuild(index, second)
		if err != nil || len(got.Builds) != 1 || !reflect.DeepEqual(got.Builds[0], binaryBuild()) || got.FormatVersion != 2 {
			t.Fatalf("promotion reverse=%t: %+v, %v", reverse, got, err)
		}
	}
	index, err := addToolchainBuild(toolchainIndex{FormatVersion: 1, Builds: []toolchainIndexEntry{binaryBuild()}}, sourceBuild())
	if err != nil || index.FormatVersion != 1 || index.Builds[0].Source != nil {
		t.Fatalf("downgraded binary: %+v, %v", index, err)
	}
}

func TestSourceIndexMixedVersionAndOrder(t *testing.T) {
	binary := binaryBuild()
	binary.CommitTime = "2026-12-14T00:00:00Z"
	binary.Commit = strings.Repeat("f", 40)
	index, err := addToolchainBuild(toolchainIndex{FormatVersion: 1, Builds: []toolchainIndexEntry{binary}}, sourceBuild())
	if err != nil || index.FormatVersion != 2 || len(index.Builds) != 2 || index.Builds[0].Source == nil {
		t.Fatalf("v1 migration: %+v, %v", index, err)
	}
	if _, err := addToolchainBuild(toolchainIndex{FormatVersion: 1, Builds: []toolchainIndexEntry{sourceBuild()}}, binary); err == nil {
		t.Fatal("accepted source in v1")
	}
	conflict := sourceBuild()
	conflict.Compat = "0.2"
	if _, err := addToolchainBuild(toolchainIndex{FormatVersion: 2, Builds: []toolchainIndexEntry{binaryBuild()}}, conflict); err == nil {
		t.Fatal("accepted conflicting source identity")
	}
}

func TestSourceIndexRejectsMixedFields(t *testing.T) {
	for _, change := range []func(*toolchainIndexEntry){
		func(e *toolchainIndexEntry) { e.Source.Repository = "https://example.com/kigumi.git" },
		func(e *toolchainIndexEntry) { e.Tag = "v0.1.0" },
		func(e *toolchainIndexEntry) { e.ManifestURL = "https://example.com/m.json" },
		func(e *toolchainIndexEntry) { e.ManifestSHA256 = strings.Repeat("0", 64) },
		func(e *toolchainIndexEntry) { e.Platforms = []string{"linux_amd64"} },
	} {
		entry := sourceBuild()
		change(&entry)
		if err := entry.validate(); err == nil {
			t.Fatal("accepted invalid source entry")
		}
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
	if err := writeJSONAtomic(index, toolchainIndex{FormatVersion: 2, Builds: []toolchainIndexEntry{sourceBuild()}}); err != nil {
		t.Fatal(err)
	}
	if err := runToolchainIndex([]string{"--manifest", manifest, "--manifest-url", "https://example.com/manifest.json", "--previous", index, "--out", index}); err != nil {
		t.Fatal(err)
	}
	got, err := readToolchainIndex(index)
	if err != nil || len(got.Builds) != 1 || got.Builds[0].Source != nil || got.Builds[0].Tag != testTag {
		t.Fatalf("manifest promotion: %+v, %v", got, err)
	}
	data, err := os.ReadFile(index)
	if err != nil || strings.Contains(string(data), `"source"`) {
		t.Fatalf("kept source entry: %s, %v", data, err)
	}
}
