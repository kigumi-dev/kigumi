package manager

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"kigumi/internal/toolchain/sri"
)

func TestMaybeReexecInstallsPinnedCompilerAndReusesStore(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake compiler uses a POSIX shell script")
	}
	t.Setenv("KIGUMI_TOOLCHAIN_REEXEC", "")
	t.Setenv("KIGUMI_TOOLCHAIN", "auto")
	t.Setenv("KIGUMI_TOOLCHAIN_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())

	commit, err := sri.CommitFromHex(strings.Repeat("a", 40))
	if err != nil {
		t.Fatal(err)
	}
	commitTime := "2026-12-20T00:00:00Z"
	assetName := "kigumi_20261220-aaaaaaaaaaaa_" + runtime.GOOS + "_" + runtime.GOARCH + ".tar.gz"
	fake := "#!/bin/sh\n" +
		"if [ \"$1\" = version ] && [ \"$2\" = --json ]; then\n" +
		"  printf '%s\\n' '" + `{"release":"9.0.0","commit":"` + commit + `","commitTime":"` + commitTime + `","dirty":false,"compat":"9.0"}` + "'\n" +
		"  exit 0\n" +
		"fi\n" +
		"printf 'fake compiler %s\\n' \"$1\"\n" +
		"exit 7\n"
	archive := makeTestArchive(t, "kigumi", []byte(fake), 0o755)
	archiveSum := sri.SHA256Digest(archive)

	manifest := toolchainManifest{
		FormatVersion: manifestFormatVersion,
		Commit:        commit,
		CommitTime:    commitTime,
		Compat:        "9.0",
		Tag:           "v9.0.0",
		Targets:       []string{runtime.GOOS + "/" + runtime.GOARCH},
		Assets: []toolchainAsset{{
			Name:         assetName,
			SHA256:       archiveSum,
			Size:         int64(len(archive)),
			UnpackedSize: int64(len(fake)),
		}},
	}
	manifestData, _ := json.Marshal(manifest)
	manifestSum := sri.SHA256Digest(manifestData)

	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/index.json":
			entry := indexBuild{
				Commit:         commit,
				CommitTime:     commitTime,
				Compat:         "9.0",
				Tag:            "v9.0.0",
				ManifestURL:    server.URL + "/manifest.json",
				ManifestSHA256: manifestSum,
				Platforms:      []string{runtime.GOOS + "_" + runtime.GOARCH},
			}
			_ = json.NewEncoder(w).Encode(indexFile{FormatVersion: indexFormatVersion, Builds: []indexBuild{entry}})
		case "/manifest.json":
			_, _ = w.Write(manifestData)
		case "/" + assetName:
			_, _ = w.Write(archive)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Setenv("KIGUMI_INDEX_URL", server.URL+"/index.json")

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "mod.kg"), []byte("Module { name: \"pinned\" }\nToolchain { kigumi: Kigumi { version: \">=9.0\" } }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	var buf bytes.Buffer
	reexec, code, err := MaybeReexec([]string{"kigumi", "version"}, testOptions(), &buf)
	if err != nil {
		t.Fatal(err)
	}
	if !reexec || code != 7 {
		t.Fatalf("reexec=%v code=%d, want reexec true code 7", reexec, code)
	}
	if _, _, ok := readStored(mustStoreRoot(t), commit); !ok {
		t.Fatal("downloaded compiler was not stored")
	}

	// A second invocation must reuse the installed artifact even with no network.
	server.Close()
	t.Setenv("KIGUMI_INDEX_URL", "http://127.0.0.1:1/index.json")
	reexec, code, err = MaybeReexec([]string{"kigumi", "version"}, testOptions(), &buf)
	if err != nil {
		t.Fatalf("offline reuse failed: %v", err)
	}
	if !reexec || code != 7 {
		t.Fatalf("reuse reexec=%v code=%d", reexec, code)
	}
}

func TestSourceBuildFallback(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("source recipe uses a POSIX shell")
	}
	t.Setenv("KIGUMI_TOOLCHAIN_REEXEC", "")
	t.Setenv("KIGUMI_TOOLCHAIN", "auto")
	t.Setenv("KIGUMI_TOOLCHAIN_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("KIGUMI_TOOLCHAIN_ALLOW_LOCAL_SOURCE", "1")

	repo := t.TempDir()
	makePy := `import base64, os, subprocess, sys
root = os.path.dirname(os.path.abspath(__file__))
hex_commit = subprocess.check_output(["git", "-C", root, "rev-parse", "HEAD"], text=True).strip()
commit = "sha1-" + base64.b64encode(bytes.fromhex(hex_commit)).decode()
body = """#!/bin/sh
if [ "$1" = version ] && [ "$2" = --json ]; then
  printf '%s\\n' '{"release":"9.0.0","commit":"__COMMIT__","commitTime":"2026-12-20T00:00:00Z","dirty":false,"compat":"9.0"}'
  exit 0
fi
echo fake-source
""".replace("__COMMIT__", commit)
with open(sys.argv[1], "w") as f:
    f.write(body)
os.chmod(sys.argv[1], 0o755)
`
	if err := os.WriteFile(filepath.Join(repo, "make.py"), []byte(makePy), 0o644); err != nil {
		t.Fatal(err)
	}
	recipe := `{"formatVersion":1,"tools":["python3","git"],"steps":[{"tool":"python3","args":["make.py","${output}"]}]}`
	if err := os.WriteFile(filepath.Join(repo, ".kigumi-toolchain-build.json"), []byte(recipe), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init", "-q"},
		{"config", "user.email", "t@example.com"},
		{"config", "user.name", "t"},
		{"add", "."},
		{"commit", "-qm", "source"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	cmd := exec.Command("git", "rev-parse", "HEAD")
	cmd.Dir = repo
	head, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	commit, err := sri.CommitFromHex(strings.TrimSpace(string(head)))
	if err != nil {
		t.Fatal(err)
	}

	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		entry := indexBuild{
			Commit:     commit,
			CommitTime: "2026-12-20T00:00:00Z",
			Compat:     "9.0",
			Source:     &indexSource{Repository: "file://" + repo},
		}
		_ = json.NewEncoder(w).Encode(indexFile{FormatVersion: indexFormatVersion, Builds: []indexBuild{entry}})
	}))
	defer server.Close()
	t.Setenv("KIGUMI_INDEX_URL", server.URL+"/index.json")

	dir := t.TempDir()
	manifest := "Module { name: \"pinned\" }\nToolchain { kigumi: Kigumi { version: \">=9.0\", source: Source { repo: \"github.com/kigumi-dev/kigumi\", commit: \"" + commit + "\" } } }\n"
	if err := os.WriteFile(filepath.Join(dir, "mod.kg"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	reexec, code, err := MaybeReexec([]string{"kigumi", "run"}, testOptions(), &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	if !reexec || code != 0 {
		t.Fatalf("source build reexec=%v code=%d", reexec, code)
	}
	if _, _, ok := readStored(mustStoreRoot(t), commit); !ok {
		t.Fatal("source-built compiler was not stored")
	}
}

func TestLocalModeAndOfflineOnlyWarnWhenMismatch(t *testing.T) {
	t.Setenv("KIGUMI_TOOLCHAIN_REEXEC", "")
	t.Setenv("KIGUMI_TOOLCHAIN_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "mod.kg"), []byte("Module { name: \"pinned\" }\nToolchain { kigumi: Kigumi { version: \">=9.0\" } }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	t.Setenv("KIGUMI_TOOLCHAIN", "local")
	var buf bytes.Buffer
	reexec, code, err := MaybeReexec([]string{"kigumi", "version"}, testOptions(), &buf)
	if err != nil || reexec || code != 0 {
		t.Fatalf("local mode mismatch: reexec=%v code=%d err=%v", reexec, code, err)
	}
	if !strings.Contains(buf.String(), "warning") || !strings.Contains(buf.String(), "needs kigumi") {
		t.Fatalf("local mode mismatch warning = %q", buf.String())
	}
	t.Setenv("KIGUMI_TOOLCHAIN", "auto")
	buf.Reset()
	reexec, code, err = MaybeReexec([]string{"kigumi", "version", "--offline"}, testOptions(), &buf)
	if err != nil || reexec || code != 0 {
		t.Fatalf("offline mismatch should skip updating: reexec=%v code=%d err=%v", reexec, code, err)
	}
	if !strings.Contains(buf.String(), "update skipped") || !strings.Contains(buf.String(), "offline") {
		t.Fatalf("offline mismatch warning = %q", buf.String())
	}
}

func TestMaybeReexecSkipsUnavailableIndexAndWarns(t *testing.T) {
	t.Setenv("KIGUMI_TOOLCHAIN_REEXEC", "")
	t.Setenv("KIGUMI_TOOLCHAIN", "")
	t.Setenv("KIGUMI_TOOLCHAIN_HOME", t.TempDir())
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()
	t.Setenv("KIGUMI_INDEX_URL", server.URL+"/index.json")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "mod.kg"), []byte("Module { name: \"future\" }\nToolchain { kigumi: Kigumi { version: \">=9.0\" } }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	var buf bytes.Buffer
	reexec, code, err := MaybeReexec([]string{"kigumi", "get"}, testOptions(), &buf)
	if err != nil || reexec || code != 0 {
		t.Fatalf("unavailable index should skip updating: reexec=%v code=%d err=%v", reexec, code, err)
	}
	out := buf.String()
	if !strings.Contains(out, "warning") || !strings.Contains(out, "HTTP 404") || !strings.Contains(out, "needs kigumi >=9.0") {
		t.Fatalf("unavailable index warning = %q", out)
	}
}

func TestMaybeReexecWarnsWithoutFetchingWhenMismatchAboveMinimum(t *testing.T) {
	t.Setenv("KIGUMI_TOOLCHAIN_REEXEC", "")
	t.Setenv("KIGUMI_TOOLCHAIN", "")
	t.Setenv("KIGUMI_TOOLCHAIN_HOME", t.TempDir())
	hits := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		http.NotFound(w, r)
	}))
	defer server.Close()
	t.Setenv("KIGUMI_INDEX_URL", server.URL+"/index.json")
	dir := t.TempDir()
	manifest := "Module { name: \"pinned\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\", source: Source { repo: \"github.com/kigumi-dev/kigumi\", tag: \"v9.0.0\" } } }\n"
	if err := os.WriteFile(filepath.Join(dir, "mod.kg"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	var buf bytes.Buffer
	reexec, code, err := MaybeReexec([]string{"kigumi", "get"}, testOptions(), &buf)
	if err != nil || reexec || code != 0 {
		t.Fatalf("mismatch above minimum should only warn: reexec=%v code=%d err=%v", reexec, code, err)
	}
	if hits != 0 {
		t.Fatalf("mismatch above minimum fetched the index %d times", hits)
	}
	if !strings.Contains(buf.String(), "warning") || !strings.Contains(buf.String(), "toolchain switch") {
		t.Fatalf("mismatch warning = %q", buf.String())
	}
}

func testOptions() Options {
	cwd, _ := os.Getwd()
	home, _ := os.UserHomeDir()
	return Options{Cwd: cwd, Home: home, Env: os.Environ(), LookPath: exec.LookPath}
}

func mustStoreRoot(t *testing.T) string {
	t.Helper()
	root, err := testOptions().storeRoot()
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func makeTestArchive(t *testing.T, name string, body []byte, mode int64) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: mode, Size: int64(len(body)), Typeflag: tar.TypeReg, ModTime: time.Unix(0, 0)}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(body); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
