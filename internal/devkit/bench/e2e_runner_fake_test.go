package bench

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type fakeE2E struct {
	repoRoot string
	workDir  string
	logPath  string
	goTool   string
}

func newFakeE2E(t *testing.T, workRel string) *fakeE2E {
	t.Helper()
	repoRoot := t.TempDir()
	workDir := workRel
	if !filepath.IsAbs(workDir) {
		workDir = filepath.Join(repoRoot, workDir)
	}
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(t.TempDir(), "go")
	template := filepath.Join(t.TempDir(), "fake-exe")
	logPath := filepath.Join(t.TempDir(), "log")
	goScript := `#!/bin/sh
set -eu
log=${E2E_LOG:?}
printf 'go %s\n' "$*" >> "$log"
if [ "$1" = build ]; then
  shift
  out=
  while [ $# -gt 0 ]; do
    if [ "$1" = -o ]; then out=$2; shift 2; continue; fi
    shift
  done
  [ -n "$out" ] || exit 1
  cp "$E2E_TEMPLATE" "$out"
  chmod +x "$out"
fi
`
	exeScript := `#!/bin/sh
log=${E2E_LOG:?}
printf 'exe %s\n' "$*" >> "$log"
case " $* " in
  *" check "*)
    if [ -e "$KIGUMI_PKG_CACHE/warm" ]; then
      printf 'check warm cache=%s xdg=%s\n' "$KIGUMI_PKG_CACHE" "$XDG_CACHE_HOME" >> "$log"
    else
      mkdir -p "$KIGUMI_PKG_CACHE"
      : > "$KIGUMI_PKG_CACHE/warm"
      printf 'check cold cache=%s xdg=%s\n' "$KIGUMI_PKG_CACHE" "$XDG_CACHE_HOME" >> "$log"
    fi
    ;;
esac
prev=
out=
for a in "$@"; do
  if [ "$prev" = -o ]; then out=$a; prev=; continue; fi
  if [ "$a" = -o ]; then prev=-o; fi
done
if [ -n "$out" ]; then
  printf '%s\n' '#!/bin/sh' 'exit 0' > "$out"
  chmod +x "$out"
fi
exit 0
`
	if err := os.WriteFile(bin, []byte(goScript), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(template, []byte(exeScript), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("E2E_LOG", logPath)
	t.Setenv("E2E_TEMPLATE", template)
	return &fakeE2E{repoRoot: repoRoot, workDir: workDir, logPath: logPath, goTool: bin}
}

func (f *fakeE2E) lookup(name string) (string, error) {
	if name == "go" {
		return f.goTool, nil
	}
	return exec.LookPath(name)
}

func (f *fakeE2E) log(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(f.logPath)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

type failAfterWriter struct {
	allowed int
}

func (w *failAfterWriter) Write(p []byte) (int, error) {
	if w.allowed > 0 {
		w.allowed--
		return len(p), nil
	}
	return 0, errors.New("output closed")
}

func TestRunE2EReturnsEventWriteError(t *testing.T) {
	fake := newFakeE2E(t, "work")
	w := &failAfterWriter{allowed: 1}
	err := RunE2E(E2EOptions{
		Lookup:   fake.lookup,
		RepoRoot: fake.repoRoot,
		Module:   "examples/tour",
		StdRoot:  "std",
		WorkDir:  fake.workDir,
		Env:      os.Environ(),
	}, w)
	if err == nil || !strings.Contains(err.Error(), "write check-cold event") {
		t.Fatalf("RunE2E with failing writer = %v, want the check-cold write error", err)
	}
}

func TestRunE2ERelativeWorkDirArtifactBytes(t *testing.T) {
	fake := newFakeE2E(t, "work")
	var out bytes.Buffer
	err := RunE2E(E2EOptions{
		Lookup:   fake.lookup,
		RepoRoot: fake.repoRoot,
		Module:   "examples/tour",
		StdRoot:  "std",
		WorkDir:  "work",
		Env:      os.Environ(),
	}, &out)
	if err != nil {
		t.Fatalf("RunE2E: %v\n%s", err, out.String())
	}
	var build E2EEvent
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		var e E2EEvent
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatalf("bad event %q: %v", line, err)
		}
		if e.Phase == "build-link" {
			build = e
		}
	}
	if build.ArtifactBytes != 17 {
		t.Fatalf("build-link artifactBytes = %d, want 17 (log: %s)", build.ArtifactBytes, fake.log(t))
	}
}

func TestRunE2EColdCheckUsesIsolatedCache(t *testing.T) {
	t.Setenv("KIGUMI_PKG_CACHE", "/ambient/pkg")
	t.Setenv("XDG_CACHE_HOME", "/ambient/xdg")
	fake := newFakeE2E(t, "work")
	marker := filepath.Join(fake.workDir, "cache", "pkg", "warm")
	if err := os.MkdirAll(filepath.Dir(marker), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(marker, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	err := RunE2E(E2EOptions{
		Lookup:   fake.lookup,
		RepoRoot: fake.repoRoot,
		Module:   "examples/tour",
		StdRoot:  "std",
		WorkDir:  fake.workDir,
		Env:      os.Environ(),
	}, &out)
	if err != nil {
		t.Fatalf("RunE2E: %v\n%s", err, out.String())
	}
	log := fake.log(t)
	wantCache := "cache=" + filepath.Join(fake.workDir, "cache", "pkg")
	wantXDG := "xdg=" + filepath.Join(fake.workDir, "cache", "xdg")
	if !strings.Contains(log, "check cold "+wantCache+" "+wantXDG) {
		t.Fatalf("first check was not cold in the run cache:\n%s", log)
	}
	if !strings.Contains(log, "check warm "+wantCache+" "+wantXDG) {
		t.Fatalf("second check did not reuse the run cache:\n%s", log)
	}
}
