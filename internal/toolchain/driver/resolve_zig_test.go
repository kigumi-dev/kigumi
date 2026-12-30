package driver_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"kigumi/internal/toolchain/driver"
	"kigumi/internal/toolchain/version"
	"kigumi/internal/toolchain/zig/store"
)

func fakeZigReporting(t *testing.T, version string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fake zig script needs a POSIX shell")
	}
	path := filepath.Join(t.TempDir(), "zig")
	script := "#!/bin/sh\nif [ \"$1\" = version ]; then echo '" + version + "'; exit 0; fi\nexit 1\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func fakeZigFailing(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fake zig script needs a POSIX shell")
	}
	path := filepath.Join(t.TempDir(), "zig")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// loadPinned isolates ZigHome in an empty store so these tests never see a
// real managed install; Offline defaults to true to avoid the real network.
func loadPinned(t *testing.T, zigPin, zigPath string) (*driver.Module, error) {
	t.Helper()
	return loadPinnedOpts(t, zigPin, zigPath, driver.LoadOptions{Compiler: testCompiler(), Offline: true})
}

func loadPinnedOpts(t *testing.T, zigPin, zigPath string, extra driver.LoadOptions) (*driver.Module, error) {
	t.Helper()
	root := t.TempDir()
	src := "Module {\n    name: \"pinned\"\n}\nToolchain {\n    kigumi: Kigumi { version: \">=0.1\" }\n"
	if zigPin != "" {
		src += "    zig: Zig { version: \"" + zigPin + "\" }\n"
	}
	src += "}\n"
	if err := os.WriteFile(filepath.Join(root, "mod.kg"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "main.kg"), []byte("print \"hello\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	std, _ := filepath.Abs("../../../std")
	opts := extra
	opts.StdRoot, opts.ZigPath = std, zigPath
	if opts.ZigHome == "" {
		opts.ZigHome = t.TempDir()
	}
	return driver.LoadModule(root, opts)
}

func TestResolveZigMatch(t *testing.T) {
	t.Parallel()
	zig := fakeZigReporting(t, "0.17.0")
	m, err := loadPinned(t, "0.17.0", zig)
	if err != nil {
		t.Fatal(err)
	}
	path, err := m.ResolveZig()
	if err != nil || path != zig {
		t.Fatalf("path=%q err=%v, want %q nil", path, err, zig)
	}
}

func TestResolveZigMismatch(t *testing.T) {
	t.Parallel()
	zig := fakeZigReporting(t, "0.16.0-dev.2287+eb3f16db5")
	m, err := loadPinned(t, "0.17.0", zig)
	if err != nil {
		t.Fatal(err)
	}
	_, err = m.ResolveZig()
	if err == nil {
		t.Fatal("expected an explicit override mismatch")
	}
	if !strings.Contains(err.Error(), "E1562") || !strings.Contains(err.Error(), "0.17.0") || !strings.Contains(err.Error(), zig) {
		t.Errorf("want E1562 naming the path and pin, got: %v", err)
	}
}

func TestResolveZigVersionUnknown(t *testing.T) {
	t.Parallel()
	zig := fakeZigFailing(t)
	m, err := loadPinned(t, "0.17.0", zig)
	if err != nil {
		t.Fatal(err)
	}
	_, err = m.ResolveZig()
	if err == nil {
		t.Fatal("expected an explicit override version error")
	}
	got := err.Error()
	if !strings.Contains(got, "E1561") || !strings.Contains(got, zig) {
		t.Fatalf("want E1561 naming the override, got: %v", got)
	}
	if strings.Contains(got, "{want}") || strings.Contains(got, "{detail}") {
		t.Errorf("want every template hole filled, got an unfilled placeholder: %v", got)
	}
}

func TestResolveZigMissingWithPin(t *testing.T) {
	t.Parallel()
	missing := filepath.Join(t.TempDir(), "does-not-exist")
	m, err := loadPinned(t, "0.17.0", missing)
	if err != nil {
		t.Fatal(err)
	}
	_, err = m.ResolveZig()
	if err == nil || !strings.Contains(err.Error(), "E1560") {
		t.Errorf("want E1560 for a missing explicit override, got: %v", err)
	}
}

func TestResolveZigOfflineDiagnosticNamesOverride(t *testing.T) {
	t.Parallel()
	missing := filepath.Join(t.TempDir(), "does-not-exist")
	m, err := loadPinned(t, "0.17.0", missing)
	if err != nil {
		t.Fatal(err)
	}
	_, err = m.ResolveZig()
	if err == nil || !strings.Contains(err.Error(), "KIGUMI_ZIG") || !strings.Contains(err.Error(), missing) {
		t.Errorf("want the override diagnostic to name KIGUMI_ZIG and the path, got: %v", err)
	}
}

func TestResolveZigOverrideBeatsPath(t *testing.T) {
	zig := fakeZigReporting(t, "0.17.0")
	t.Setenv("PATH", t.TempDir())
	m, err := loadPinned(t, "0.17.0", zig)
	if err != nil {
		t.Fatal(err)
	}
	path, err := m.ResolveZig()
	if err != nil || path != zig {
		t.Fatalf("an explicit KIGUMI_ZIG must win over PATH: path=%q err=%v", path, err)
	}
}

func TestResolveZigUnpinnedUsesDefaultFromStore(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	home := t.TempDir()
	st, err := store.Stage(home, version.Zig)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.BinaryPath(st.Dir), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := st.Commit(); err != nil {
		t.Fatal(err)
	}
	m, err := loadPinnedOpts(t, "", "", driver.LoadOptions{Compiler: testCompiler(), Offline: true, ZigHome: home})
	if err != nil {
		t.Fatal(err)
	}
	path, err := m.ResolveZig()
	if err != nil || path != store.BinaryPath(filepath.Join(home, version.Zig)) {
		t.Fatalf("path=%q err=%v", path, err)
	}
}

func TestResolveZigOfflineWithEmptyStoreIsE1563(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	for _, pin := range []string{"", "0.17.0"} {
		m, err := loadPinned(t, pin, "")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := m.ResolveZig(); err == nil || !strings.Contains(err.Error(), "E1563") {
			t.Errorf("pin %q: want E1563, got %v", pin, err)
		}
	}
}

func TestCCompilerForRefusesWrongZig(t *testing.T) {
	t.Parallel()
	zig := fakeZigReporting(t, "0.16.0-dev.2287+eb3f16db5")
	m, err := loadPinned(t, "0.17.0", zig)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := driver.CCompilerFor(m); err == nil {
		t.Fatal("expected CCompilerFor to refuse a zig that does not satisfy the pin")
	}
}

func stageDefaultZig(t *testing.T, home string) string {
	t.Helper()
	st, err := store.Stage(home, version.Zig)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.BinaryPath(st.Dir), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := st.Commit(); err != nil {
		t.Fatal(err)
	}
	return store.BinaryPath(filepath.Join(home, version.Zig))
}

func TestNoZigPathLookup(t *testing.T) {
	decoy := fakeZigReporting(t, "9.9.9")
	t.Setenv("PATH", filepath.Dir(decoy)+string(os.PathListSeparator)+"/nonexistent")
	home := t.TempDir()
	want := stageDefaultZig(t, home)
	for _, pin := range []string{"", version.Zig} {
		m, err := loadPinnedOpts(t, pin, "", driver.LoadOptions{Compiler: testCompiler(), Offline: true, ZigHome: home})
		if err != nil {
			t.Fatal(err)
		}
		if got, err := m.ResolveZig(); err != nil || got != want {
			t.Errorf("pin %q: ResolveZig = %q, %v; want the store's %q", pin, got, err, want)
		}
		if cc, err := driver.CCompilerFor(m); err != nil || len(cc) != 2 || cc[0] != want {
			t.Errorf("pin %q: CCompilerFor = %v, %v; want the store's zig", pin, cc, err)
		}
	}
	empty := t.TempDir()
	m, err := loadPinnedOpts(t, "", "", driver.LoadOptions{Compiler: testCompiler(), Offline: true, ZigHome: empty})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := m.ResolveZig(); err == nil || !strings.Contains(err.Error(), "E1563") {
		t.Errorf("an empty store with a zig on PATH must not resolve: %q, %v", got, err)
	}
}

func TestExplicitCCompilerIsUsedAsIs(t *testing.T) {
	cc := fakeZigReporting(t, "1.0.0")
	o := testCompiler()
	o.CC = cc
	m, err := loadPinnedOpts(t, "", "", driver.LoadOptions{Compiler: o, Offline: true})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := driver.CCompilerFor(m); err != nil || len(got) != 1 || got[0] != cc {
		t.Fatalf("CCompilerFor = %v, %v; want [%s]", got, err, cc)
	}
	o.CC = filepath.Join(t.TempDir(), "missing")
	m, err = loadPinnedOpts(t, "", "", driver.LoadOptions{Compiler: o, Offline: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := driver.CCompilerFor(m); err == nil || !strings.Contains(err.Error(), "KIGUMI_CC") {
		t.Fatalf("a missing KIGUMI_CC must be an error, got %v", err)
	}
}

func TestResolveZigUnpinnedChecksExplicitZig(t *testing.T) {
	t.Parallel()
	wrong := fakeZigReporting(t, "9.9.9")
	m, err := loadPinned(t, "", wrong)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.ResolveZig(); err == nil || !strings.Contains(err.Error(), "E1562") {
		t.Errorf("want E1562 for a wrong-version KIGUMI_ZIG on an unpinned module, got %v", err)
	}
	notZig := fakeZigFailing(t)
	m, err = loadPinned(t, "", notZig)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.ResolveZig(); err == nil || !strings.Contains(err.Error(), "E1561") {
		t.Errorf("want E1561 for a KIGUMI_ZIG that does not report a version, got %v", err)
	}
	ok := fakeZigReporting(t, version.Zig)
	m, err = loadPinned(t, "", ok)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := m.ResolveZig(); err != nil || got != ok {
		t.Errorf("a matching KIGUMI_ZIG must resolve: %q, %v", got, err)
	}
}
