package manager

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"kigumi/internal/toolchain/sri"
)

type testArchiveEntry struct {
	name     string
	body     []byte
	typeflag byte
}

func writeTestTarGz(t *testing.T, entries ...testArchiveEntry) string {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, entry := range entries {
		flag := entry.typeflag
		if flag == 0 {
			flag = tar.TypeReg
		}
		hdr := &tar.Header{Name: entry.name, Mode: 0o644, Size: int64(len(entry.body)), Typeflag: flag}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if len(entry.body) > 0 {
			if _, err := tw.Write(entry.body); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "archive.tar.gz")
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestExtractTarGzRejectsUnsafeAndDuplicateEntries(t *testing.T) {
	cases := []struct {
		name    string
		entries []testArchiveEntry
	}{
		{"parent traversal", []testArchiveEntry{{name: "../kigumi", body: []byte("x")}}},
		{"absolute path", []testArchiveEntry{{name: "/kigumi", body: []byte("x")}}},
		{"colon", []testArchiveEntry{{name: "kigumi:evil", body: []byte("x")}}},
		{"backslash", []testArchiveEntry{{name: `dir\kigumi`, body: []byte("x")}}},
		{"inner dotdot", []testArchiveEntry{{name: "pkg/../kigumi", body: []byte("x")}}},
		{"double slash", []testArchiveEntry{{name: "pkg//kigumi", body: []byte("x")}}},
		{"windows invalid char", []testArchiveEntry{{name: "kigumi?", body: []byte("x")}}},
		{"windows reserved", []testArchiveEntry{{name: "CON", body: []byte("x")}}},
		{"duplicate", []testArchiveEntry{
			{name: "kigumi", body: []byte("first")},
			{name: "kigumi", body: []byte("second")},
		}},
		{"duplicate normalized", []testArchiveEntry{
			{name: "./kigumi", body: []byte("first")},
			{name: "kigumi", body: []byte("second")},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			archive := writeTestTarGz(t, tc.entries...)
			dest := t.TempDir()
			if err := extractTarGz(archive, dest, 1<<20); err == nil {
				t.Fatal("accepted an unsafe or duplicate archive entry")
			}
		})
	}
}

func TestArchiveEntryNameRejectsUnsafeNames(t *testing.T) {
	for _, raw := range []string{"", ".", "..", "../kigumi", "/kigumi", "kigumi:evil", `dir\kigumi`, "pkg//kigumi", "kigumi?", "CON", "kigumi."} {
		if name, err := archiveEntryName(raw); err == nil {
			t.Fatalf("accepted unsafe archive name %q as %q", raw, name)
		}
	}
	if got, err := archiveEntryName("./pkg/kigumi"); err != nil || got != "pkg/kigumi" {
		t.Fatalf("archiveEntryName(%q) = %q, %v", "./pkg/kigumi", got, err)
	}
}

func TestExtractTarGzExtractsRegularFiles(t *testing.T) {
	archive := writeTestTarGz(t,
		testArchiveEntry{name: "pkg", typeflag: tar.TypeDir},
		testArchiveEntry{name: "./pkg/kigumi", body: []byte("binary")},
		testArchiveEntry{name: "pkg/LICENSE", body: []byte("license")},
	)
	dest := t.TempDir()
	if err := extractTarGz(archive, dest, 1<<20); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dest, "pkg", "kigumi"))
	if err != nil || string(got) != "binary" {
		t.Fatalf("extracted binary = %q, %v", got, err)
	}
	got, err = os.ReadFile(filepath.Join(dest, "pkg", "LICENSE"))
	if err != nil || string(got) != "license" {
		t.Fatalf("extracted license = %q, %v", got, err)
	}
}

func TestFindBinaryRejectsDuplicates(t *testing.T) {
	write := func(t *testing.T, root, rel string) {
		t.Helper()
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("binary"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name    string
		files   []string
		wantErr bool
	}{
		{"root binary", []string{"kigumi"}, false},
		{"nested binary", []string{"pkg/kigumi"}, false},
		{"root and nested", []string{"kigumi", "pkg/kigumi"}, true},
		{"both names", []string{"kigumi", "kigumi.exe"}, true},
		{"missing", []string{"README.md"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			for _, rel := range tc.files {
				write(t, root, rel)
			}
			got, err := findBinary(root)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("accepted duplicate or missing binary %q", got)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if filepath.Base(got) != filepath.Base(tc.files[0]) {
				t.Fatalf("found %q, want %q", got, tc.files[0])
			}
		})
	}
}

func testManifestFixture(t *testing.T) (toolchainManifest, buildRef) {
	t.Helper()
	commit, err := sri.CommitFromHex(strings.Repeat("a", 40))
	if err != nil {
		t.Fatal(err)
	}
	commitTime := "2026-12-20T00:00:00Z"
	assetName, err := manifestAssetName(commit, commitTime, "linux", "amd64")
	if err != nil {
		t.Fatal(err)
	}
	manifest := toolchainManifest{
		FormatVersion: manifestFormatVersion,
		Commit:        commit,
		CommitTime:    commitTime,
		Compat:        "9.0",
		Tag:           "v9.0.0",
		Targets:       []string{"linux/amd64"},
		Assets: []toolchainAsset{{
			Name:         assetName,
			SHA256:       sri.SHA256Digest([]byte("archive")),
			Size:         7,
			UnpackedSize: 7,
		}},
	}
	ref := buildRef{Commit: commit, CommitTime: commitTime, Compat: "9.0", Tag: "v9.0.0"}
	return manifest, ref
}

func cloneTestManifest(m toolchainManifest) toolchainManifest {
	m.Targets = append([]string(nil), m.Targets...)
	m.Assets = append([]toolchainAsset(nil), m.Assets...)
	return m
}

func TestValidateManifestRejectsMalformedManifests(t *testing.T) {
	base, ref := testManifestFixture(t)
	assetNameFor := func(t *testing.T, goos, goarch string) string {
		t.Helper()
		name, err := manifestAssetName(base.Commit, base.CommitTime, goos, goarch)
		if err != nil {
			t.Fatal(err)
		}
		return name
	}
	valid := func() toolchainManifest {
		m := cloneTestManifest(base)
		m.Targets = []string{"linux/amd64", "darwin/arm64"}
		second := m.Assets[0]
		second.Name = assetNameFor(t, "darwin", "arm64")
		m.Assets = append(m.Assets, second)
		return m
	}
	cases := []struct {
		name     string
		manifest toolchainManifest
	}{
		{"valid multiple targets", valid()},
		{"duplicate target", func() toolchainManifest {
			m := cloneTestManifest(base)
			m.Targets = []string{"linux/amd64", "linux/amd64"}
			m.Assets = append(m.Assets, m.Assets[0])
			return m
		}()},
		{"duplicate asset", func() toolchainManifest {
			m := cloneTestManifest(base)
			m.Targets = []string{"linux/amd64", "darwin/arm64"}
			m.Assets = append(m.Assets, m.Assets[0])
			return m
		}()},
		{"extra asset", func() toolchainManifest {
			m := cloneTestManifest(base)
			m.Assets = append(m.Assets, m.Assets[0])
			return m
		}()},
		{"missing asset", func() toolchainManifest {
			m := cloneTestManifest(base)
			m.Targets = []string{"linux/amd64", "darwin/arm64"}
			return m
		}()},
		{"invalid target missing arch", func() toolchainManifest {
			m := cloneTestManifest(base)
			m.Targets = []string{"linux"}
			return m
		}()},
		{"invalid target uppercase", func() toolchainManifest {
			m := cloneTestManifest(base)
			m.Targets = []string{"Linux/amd64"}
			return m
		}()},
		{"invalid target traversal", func() toolchainManifest {
			m := cloneTestManifest(base)
			m.Targets = []string{"../amd64"}
			return m
		}()},
		{"unsafe asset name", func() toolchainManifest {
			m := cloneTestManifest(base)
			m.Assets[0].Name = "../" + m.Assets[0].Name
			return m
		}()},
		{"asset for wrong target", func() toolchainManifest {
			m := cloneTestManifest(base)
			m.Assets[0].Name = assetNameFor(t, "linux", "arm64")
			return m
		}()},
		{"invalid asset sha", func() toolchainManifest {
			m := cloneTestManifest(base)
			m.Assets[0].SHA256 = "sha256-not-a-digest"
			return m
		}()},
		{"invalid asset size", func() toolchainManifest {
			m := cloneTestManifest(base)
			m.Assets[0].Size = 0
			return m
		}()},
		{"invalid asset url", func() toolchainManifest {
			m := cloneTestManifest(base)
			m.Assets[0].URL = "http://example.com/kigumi.tar.gz"
			return m
		}()},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateManifest(tc.manifest, ref)
			if tc.name == "valid multiple targets" {
				if err != nil {
					t.Fatalf("rejected valid manifest: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("accepted malformed manifest")
			}
		})
	}
}

func TestManifestAssetForHostRejectsAmbiguity(t *testing.T) {
	manifest, _ := testManifestFixture(t)
	target := runtime.GOOS + "/" + runtime.GOARCH
	name, err := manifestAssetName(manifest.Commit, manifest.CommitTime, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Fatal(err)
	}
	manifest.Targets = []string{target}
	manifest.Assets = []toolchainAsset{{
		Name:         name,
		SHA256:       sri.SHA256Digest([]byte("archive")),
		Size:         7,
		UnpackedSize: 7,
	}}
	if _, _, err := manifestAssetForHost(manifest, "https://example.com/manifest.json"); err != nil {
		t.Fatalf("valid manifest rejected: %v", err)
	}
	manifest.Assets = append(manifest.Assets, manifest.Assets[0])
	if _, _, err := manifestAssetForHost(manifest, "https://example.com/manifest.json"); err == nil {
		t.Fatal("accepted duplicate host assets")
	}
}
