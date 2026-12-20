package main

import (
	"archive/tar"
	"path/filepath"
	"strings"
	"testing"
)

func TestGenerateAndVerifyCompilerManagerManifest(t *testing.T) {
	dir, targets, targetsFile := fixtureDir(t)
	root := versionRoot(t)
	for _, target := range targets {
		archiveFixture(t, filepath.Join(dir, "kigumi_"+testVersion+"_"+target.AssetSuffix()+".tar.gz"),
			tar.Header{Name: target.BinaryName(), Mode: 0o755, Typeflag: tar.TypeReg, Size: 37})
	}
	m, err := makeToolchainManifestAt(dir, testIdentity, testTag, targets, testReleaseBase)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeJSONAtomic(filepath.Join(dir, toolchainManifestName), m); err != nil {
		t.Fatal(err)
	}
	prov, err := buildProvenance(dir, filepath.Join(dir, provName), provenanceInputs{
		Repository: "kigumi-org/kigumi", Ref: "refs/tags/" + testTag, Commit: testCommit,
		Workflow: "kigumi-org/kigumi/.github/workflows/release.yml@refs/tags/" + testTag,
		RunID:    "42", Version: testVersion, Tag: testTag, Targets: targetNames(targets),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(filepath.Join(dir, provName), prov); err != nil {
		t.Fatal(err)
	}
	generate(t, dir, root, targetsFile)
	if err := verify(t, dir, root, targetsFile); err != nil {
		t.Fatal(err)
	}
	sums, err := readChecksums(filepath.Join(dir, checksumsName))
	if err != nil || sums[toolchainManifestName] == "" {
		t.Fatalf("manager manifest checksum: %v, %v", sums, err)
	}
	badTime := m
	badTime.CommitTime = "2026-12-16T10:11:12Z"
	if err := writeJSONAtomic(filepath.Join(dir, toolchainManifestName), badTime); err != nil {
		t.Fatal(err)
	}
	if err := verify(t, dir, root, targetsFile); err == nil || !strings.Contains(err.Error(), "commit time") {
		t.Fatalf("manager manifest with wrong commit time: %v", err)
	}
	badURL := m
	badURL.Assets = append([]toolchainAsset(nil), m.Assets...)
	badURL.Assets[0].URL = "https://example.com/wrong/"
	if err := writeJSONAtomic(filepath.Join(dir, toolchainManifestName), badURL); err != nil {
		t.Fatal(err)
	}
	if err := verify(t, dir, root, targetsFile); err == nil || !strings.Contains(err.Error(), "archive does not match") {
		t.Fatalf("manager manifest with wrong asset URL: %v", err)
	}
	m.Assets[0].UnpackedSize++
	if err := writeJSONAtomic(filepath.Join(dir, toolchainManifestName), m); err != nil {
		t.Fatal(err)
	}
	if err := verify(t, dir, root, targetsFile); err == nil || !strings.Contains(err.Error(), "archive does not match") {
		t.Fatalf("manager manifest with wrong unpacked size: %v", err)
	}
}
