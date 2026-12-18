package main

import (
	"archive/tar"
	"path/filepath"
	"testing"
)

func TestGenerateAndVerifyCompilerManagerManifest(t *testing.T) {
	dir, targets, targetsFile := fixtureDir(t)
	root := versionRoot(t)
	for _, target := range targets {
		archiveFixture(t, filepath.Join(dir, "kigumi_"+testVersion+"_"+target.AssetSuffix()+".tar.gz"),
			tar.Header{Name: target.BinaryName(), Mode: 0o755, Typeflag: tar.TypeReg, Size: 37})
	}
	m, err := makeToolchainManifestAt(dir, testIdentity, testTag, targets, "https://github.com/kigumi-dev/kigumi/releases/download/"+testTag)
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
	m.Assets[0].UnpackedSize++
	if err := writeJSONAtomic(filepath.Join(dir, toolchainManifestName), m); err != nil {
		t.Fatal(err)
	}
	if err := verify(t, dir, root, targetsFile); err == nil {
		t.Fatal("accepted a manager manifest with the wrong unpacked size")
	}
}
