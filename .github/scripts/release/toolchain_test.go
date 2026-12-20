package main

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

var testIdentity = toolchainIdentity{testCommitSRI, "2026-12-15T10:11:12Z", "0.1"}

func TestToolchainIdentity(t *testing.T) {
	for _, identity := range []toolchainIdentity{
		{testCommit, testIdentity.CommitTime, "0.1"},
		{testCommitSRI[:12], testIdentity.CommitTime, "0.1"},
		{testCommitSRI, "2026-02-30T00:00:00Z", "0.1"},
		{testCommitSRI, "2026-12-15T10:11:12+00:00", "0.1"},
		{testCommitSRI, testIdentity.CommitTime, "latest"},
	} {
		if err := identity.validate(); err == nil {
			t.Fatalf("accepted invalid identity %+v", identity)
		}
	}
	if err := testIdentity.validate(); err != nil {
		t.Fatal(err)
	}
	if got := testIdentity.asset(Target{"windows", "arm64"}); got != "kigumi_20261215-0123456789ab_windows_arm64.tar.gz" {
		t.Fatal(got)
	}
}

func archiveFixture(t *testing.T, file string, entries ...tar.Header) {
	t.Helper()
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	for _, h := range entries {
		if err := tw.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		if h.Size > 0 {
			if _, err := tw.Write([]byte(strings.Repeat("x", int(h.Size)))); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, close := range []func() error{tw.Close, gz.Close, f.Close} {
		if err := close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestToolchainManifestArchives(t *testing.T) {
	dir := t.TempDir()
	target := Target{"linux", "amd64"}
	file := filepath.Join(dir, testIdentity.asset(target))
	binary := tar.Header{Name: "kigumi", Mode: 0o755, Typeflag: tar.TypeReg, Size: 37}
	archiveFixture(t, file, binary)
	m, err := makeToolchainManifest(dir, testIdentity, "", []Target{target})
	if err != nil {
		t.Fatal(err)
	}
	if m.FormatVersion != 3 || m.Assets[0].UnpackedSize != 37 || m.Assets[0].Size == 0 || !ValidSHA256(m.Assets[0].SHA256) {
		t.Fatalf("incorrect metadata: %+v", m)
	}
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	entry, err := manifestIndexEntry(data, "https://example.com/build/manifest.json")
	if err != nil || !reflect.DeepEqual(entry.Platforms, []string{"linux_amd64"}) {
		t.Fatalf("entry: %+v, %v", entry, err)
	}
	for name, entries := range map[string][]tar.Header{
		"missing":      {{Name: "LICENSE", Typeflag: tar.TypeReg, Size: 2}},
		"traversal":    {binary, {Name: "../kigumi", Typeflag: tar.TypeReg, Size: 1}},
		"symlink":      {{Name: "kigumi", Typeflag: tar.TypeSymlink, Linkname: "/tmp/other"}},
		"duplicate":    {binary, binary},
		"two binaries": {binary, {Name: "pkg/kigumi", Typeflag: tar.TypeReg, Size: 2}},
		"unknown":      {binary, {Name: "unexpected", Typeflag: tar.TypeReg, Size: 2}},
	} {
		t.Run(name, func(t *testing.T) {
			archiveFixture(t, file, entries...)
			if _, err := makeToolchainManifest(dir, testIdentity, "", []Target{target}); err == nil {
				t.Fatal("accepted unusable archive")
			}
		})
	}
}

func TestToolchainIndexOrderAndConflicts(t *testing.T) {
	manifestSHA := SHA256Digest([]byte("a manifest"))
	otherManifestSHA := SHA256Digest([]byte("another manifest"))
	a := toolchainIndexEntry{toolchainIdentity: testIdentity, ManifestURL: "https://example.com/a.json", ManifestSHA256: manifestSHA, Platforms: []string{"linux_amd64"}}
	b := a
	b.Commit = mustCommitSRI(strings.Repeat("f", 40))
	index, err := addToolchainBuild(toolchainIndex{FormatVersion: 3, Builds: []toolchainIndexEntry{a}}, b)
	if err != nil || index.FormatVersion != 3 || len(index.Builds) != 2 {
		t.Fatalf("adding second build: %+v, %v", index, err)
	}
	first := a.Commit
	if b.Commit > a.Commit {
		first = b.Commit
	}
	if index.Builds[0].Commit != first {
		t.Fatalf("tie ordering: %+v", index.Builds)
	}
	again, err := addToolchainBuild(index, a)
	if err != nil || !reflect.DeepEqual(index, again) {
		t.Fatalf("idempotence: %+v, %v", again, err)
	}
	for name, mutate := range map[string]func(*toolchainIndexEntry){
		"identity":    func(e *toolchainIndexEntry) { e.CommitTime = "2026-12-16T00:00:00Z" },
		"manifest":    func(e *toolchainIndexEntry) { e.ManifestSHA256 = otherManifestSHA },
		"legacy hash": func(e *toolchainIndexEntry) { e.ManifestSHA256 = strings.Repeat("1", 64) },
		"http":        func(e *toolchainIndexEntry) { e.ManifestURL = "http://example.com/a" },
		"credentials": func(e *toolchainIndexEntry) { e.ManifestURL = "https://user:pass@example.com/a" },
		"platform":    func(e *toolchainIndexEntry) { e.Platforms = []string{"../linux_amd64"} },
	} {
		t.Run(name, func(t *testing.T) {
			changed := a
			mutate(&changed)
			if _, err := addToolchainBuild(index, changed); err == nil {
				t.Fatal("accepted conflicting or invalid entry")
			}
		})
	}
	for _, version := range []int{0, 1, 2, 4} {
		if _, err := addToolchainBuild(toolchainIndex{FormatVersion: version}, a); err == nil {
			t.Fatalf("accepted index formatVersion %d", version)
		}
	}
}

func TestToolchainMetadataFailurePreservesOutput(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "index.json")
	writeFile(t, out, "original")
	if err := writeJSONAtomic(out, strings.Repeat("x", maxMetadataBytes)); err == nil {
		t.Fatal("accepted oversized metadata")
	}
	data, err := os.ReadFile(out)
	if err != nil || string(data) != "original" {
		t.Fatalf("existing output changed: %s, %v", data, err)
	}
}

func TestToolchainIndexRejectsMissingFormatVersion(t *testing.T) {
	dir := t.TempDir()
	target := Target{"linux", "amd64"}
	archiveFixture(t, filepath.Join(dir, testIdentity.asset(target)), tar.Header{Name: "kigumi", Typeflag: tar.TypeReg, Size: 8})
	m, err := makeToolchainManifest(dir, testIdentity, "", []Target{target})
	if err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(dir, "manifest.json")
	if err := writeJSONAtomic(manifest, m); err != nil {
		t.Fatal(err)
	}
	index := filepath.Join(dir, "index.json")
	writeFile(t, index, `{"builds":[]}`)
	err = runToolchainIndex([]string{"--manifest", manifest, "--manifest-url", "https://example.com/manifest.json", "--previous", index, "--out", index})
	if err == nil {
		t.Fatal("accepted an unversioned index")
	}
	data, err := os.ReadFile(index)
	if err != nil || string(data) != `{"builds":[]}` {
		t.Fatalf("invalid input was overwritten: %s, %v", data, err)
	}
}

func TestToolchainArchiveRejectsOversizedTrailer(t *testing.T) {
	file := filepath.Join(t.TempDir(), "toolchain.tar.gz")
	archiveFixture(t, file, tar.Header{Name: "kigumi", Typeflag: tar.TypeReg, Size: 8})
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	if _, err := gz.Write(make([]byte, 1<<20)); err != nil {
		t.Fatal(err)
	}
	for _, close := range []func() error{gz.Close, f.Close} {
		if err := close(); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := toolchainBinarySize(file, "kigumi"); err == nil {
		t.Fatal("accepted a trailer exceeding the installer limit")
	}
}
