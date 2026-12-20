package manager

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"kigumi/internal/toolchain/module"
	"kigumi/internal/toolchain/sri"
	"kigumi/internal/toolchain/version"
)

func TestResolveManifestRejectsUnsupportedSourceRepo(t *testing.T) {
	tc := module.Toolchain{Kigumi: module.ToolchainKigumi{
		Version: ">=0.1",
		Source:  &module.ToolchainSource{Repo: "github.com/other/kigumi", Tag: "v0.1.0"},
	}}
	_, err := resolveManifest(tc, version.Provenance{Release: "0.1.0"}, true, Options{})
	if err == nil || !strings.Contains(err.Error(), "github.com/other/kigumi") || !strings.Contains(err.Error(), officialToolchainRepo) {
		t.Fatalf("unsupported source repo error = %v", err)
	}
}

func TestIndexByTagFallsBackToSourceBuild(t *testing.T) {
	commit, err := sri.CommitFromHex(strings.Repeat("a", 40))
	if err != nil {
		t.Fatal(err)
	}
	entry := indexBuild{
		Commit:         commit,
		CommitTime:     "2026-12-20T00:00:00Z",
		Compat:         "0.1",
		Tag:            "v0.1.0",
		ManifestURL:    "https://example.invalid/toolchain-manifest.json",
		ManifestSHA256: sri.SHA256Digest([]byte("manifest")),
		Platforms:      []string{"plan9_mips"},
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(indexFile{FormatVersion: indexFormatVersion, Builds: []indexBuild{entry}})
	}))
	defer server.Close()
	opts := Options{Cwd: t.TempDir(), Home: t.TempDir(), Env: []string{"KIGUMI_INDEX_URL=" + server.URL + "/index.json"}}
	got, err := indexByTag("v0.1.0", opts)
	if err != nil {
		t.Fatal(err)
	}
	if got.ManifestURL != "" || got.ManifestSHA256 != "" {
		t.Fatalf("fallback kept binary manifest fields: %+v", got)
	}
	if got.Source == nil || got.Source.Repository != officialToolchainRepoURL || got.Tag != "v0.1.0" {
		t.Fatalf("fallback entry = %+v", got)
	}
}
