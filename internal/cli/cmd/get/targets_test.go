package get_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"kigumi/internal/cli/clitest"
)

func TestGetRejectsSecondExistingTarget(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", filepath.Join(root, "cache"))
	for _, name := range []string{"a", "b"} {
		dir := filepath.Join(root, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "mod.kg"), clitest.Manifest(name, ""), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a, b := filepath.Join(root, "a"), filepath.Join(root, "b")
	for _, args := range [][]string{{"get", "--offline", a, b}, {"get", "--offline", b, a}} {
		code, _, errOut := clitest.Execute(t, args...)
		if code == 0 || !strings.Contains(errOut, "second target") {
			t.Fatalf("%v: exit %d stderr %q", args, code, errOut)
		}
	}
	for _, dir := range []string{a, b} {
		if _, err := os.Stat(filepath.Join(dir, "mod.lock.kg")); !os.IsNotExist(err) {
			t.Fatalf("refused get wrote a lock in %s: %v", dir, err)
		}
	}
}

func TestGetVersionlessOfflineDoesNotQueryGit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake git uses a shell script")
	}
	root := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", filepath.Join(root, "cache"))
	bin := filepath.Join(root, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(root, "git-ran")
	git := filepath.Join(bin, "git")
	if err := os.WriteFile(git, []byte("#!/bin/sh\n: > \"$KIGUMI_TEST_MARKER\"\nexit 71\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("KIGUMI_TEST_MARKER", marker)
	app := filepath.Join(root, "app")
	if err := os.MkdirAll(app, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := clitest.Manifest("app", "")
	manifestPath := filepath.Join(app, "mod.kg")
	if err := os.WriteFile(manifestPath, manifest, 0o644); err != nil {
		t.Fatal(err)
	}
	code, _, errOut := clitest.Execute(t, "get", "--offline", "github.com/audit/lib", app)
	if code == 0 || !strings.Contains(errOut, "offline") {
		t.Fatalf("versionless offline get: exit %d stderr %q", code, errOut)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("versionless offline get invoked git")
	}
	after, err := os.ReadFile(manifestPath)
	if err != nil || string(after) != string(manifest) {
		t.Fatalf("refused offline get changed mod.kg: %q, %v", after, err)
	}
}

func TestGetDirectoryEndingInKgIsModule(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", filepath.Join(root, "cache"))
	project := filepath.Join(root, "project.kg")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "mod.kg"), clitest.Manifest("app", ""), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := clitest.Execute(t, "get", "--offline", project); code != 0 {
		t.Fatalf("get on a directory ending .kg: exit %d stderr %q", code, errOut)
	}
	if _, err := os.Stat(filepath.Join(project, "mod.lock.kg")); err != nil {
		t.Fatalf("module lock missing: %v", err)
	}
	script := filepath.Join(root, "standalone.kg")
	if err := os.WriteFile(script, []byte("print 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := clitest.Execute(t, "get", "--offline", script); code != 0 {
		t.Fatalf("get on a standalone script: exit %d stderr %q", code, errOut)
	}
}
