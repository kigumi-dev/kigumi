package manager

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"kigumi/internal/toolchain/sri"
)

func writeStoredFakeToolchain(t *testing.T, commit, tag string) {
	t.Helper()
	root := mustStoreRoot(t)
	dir, err := artifactDir(root, commit)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	meta, err := json.Marshal(storedArtifact{FormatVersion: 1, Commit: commit, Compat: "9.0", Tag: tag, Binary: "kigumi"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "metadata.json"), meta, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "kigumi"), []byte("#!/bin/sh\nexit 7\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestSwitchAndUpdatePersistExplicitSelection(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake compiler uses a POSIX shell script")
	}
	t.Setenv("KIGUMI_TOOLCHAIN", "")
	t.Setenv("KIGUMI_TOOLCHAIN_REEXEC", "")
	t.Setenv("KIGUMI_TOOLCHAIN_HOME", t.TempDir())
	commit, err := sri.CommitFromHex(strings.Repeat("b", 40))
	if err != nil {
		t.Fatal(err)
	}
	writeStoredFakeToolchain(t, commit, "v9.0.0")
	opts := testOptions()
	choice, err := Switch("v9.0.0", true, opts)
	if err != nil {
		t.Fatal(err)
	}
	if choice.Commit != commit || choice.Tag != "v9.0.0" || choice.Release != "9.0.0" {
		t.Fatalf("switch choice = %+v", choice)
	}
	sel, ok, err := readSelection(opts)
	if err != nil || !ok || sel.Kind != selectionCommit || sel.Commit != commit {
		t.Fatalf("persisted selection = %+v, %v, %v", sel, ok, err)
	}
	items, err := InstalledToolchains(opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || !items[0].Selected || items[0].Tag != "v9.0.0" {
		t.Fatalf("installed toolchains = %+v", items)
	}
	t.Chdir(t.TempDir())
	reexec, code, err := MaybeReexec([]string{"kigumi", "run"}, testOptions(), &strings.Builder{})
	if err != nil || !reexec || code != 7 {
		t.Fatalf("persisted selection reexec = %v, code %d, err %v", reexec, code, err)
	}
	if _, err := Switch("auto", true, opts); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := readSelection(opts); err != nil || ok {
		t.Fatalf("auto selection should clear persisted state: %v, %v", ok, err)
	}

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "mod.kg"), []byte("Module { name: \"m\" }\nToolchain { kigumi: Kigumi { version: \">=9.0\" } }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	choice, err = Update("", true, testOptions())
	if err != nil {
		t.Fatal(err)
	}
	if choice.Commit != commit || choice.Local {
		t.Fatalf("update choice = %+v, want stored %s", choice, commit)
	}
}

func TestSwitchLocalDisablesAutomaticManifestUpdate(t *testing.T) {
	t.Setenv("KIGUMI_TOOLCHAIN", "")
	t.Setenv("KIGUMI_TOOLCHAIN_REEXEC", "")
	t.Setenv("KIGUMI_TOOLCHAIN_HOME", t.TempDir())
	opts := testOptions()
	if _, err := Switch("local", true, opts); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "mod.kg"), []byte("Module { name: \"m\" }\nToolchain { kigumi: Kigumi { version: \">=9.0\" } }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	var buf strings.Builder
	reexec, code, err := MaybeReexec([]string{"kigumi", "get"}, testOptions(), &buf)
	if err != nil || reexec || code != 0 {
		t.Fatalf("local selection: reexec=%v code=%d err=%v", reexec, code, err)
	}
	if !strings.Contains(buf.String(), "needs kigumi >=9.0") {
		t.Fatalf("local selection warning = %q", buf.String())
	}
}
