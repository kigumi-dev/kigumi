package get_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/cli/clitest"
)

// A mistyped .kg script argument to `get` must be reported as a missing
// file, not silently reclassified as a module path to add.
func TestGetMissingScriptArg(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing_script.kg")
	if code, _, errOut := clitest.Execute(t, "get", missing); code != 2 || !strings.Contains(errOut, "no such file") {
		t.Fatalf("get with no mod.kg: exit %d, stderr %q", code, errOut)
	}
	os.WriteFile(filepath.Join(dir, "mod.kg"), []byte("Module {\n    name: \"example\"\n}\nToolchain {\n    kigumi: Kigumi {\n        version: \">=0.1\"\n    }\n}\n"), 0o644)
	typo := filepath.Join(dir, "typo_script.kg")
	if code, _, errOut := clitest.Execute(t, "get", typo); code != 2 || !strings.Contains(errOut, "no such file") {
		t.Fatalf("get with a mod.kg present: exit %d, stderr %q", code, errOut)
	}
}

// Two existing module roots or scripts leave the command no single target;
// reject before either gets a lock written.
func TestGetRejectsTwoTargets(t *testing.T) {
	root := t.TempDir()
	a := filepath.Join(root, "a")
	b := filepath.Join(root, "b")
	for name, dir := range map[string]string{"example.com/a": a, "example.com/b": b} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "mod.kg"), clitest.Manifest(name, ""), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	for _, args := range [][]string{
		{"get", "--offline", a, b},
		{"get", "--offline", b, a},
	} {
		code, _, errOut := clitest.Execute(t, args...)
		if code != 2 || !strings.Contains(errOut, "one module root or script target") {
			t.Fatalf("%v: exit %d stderr %q", args, code, errOut)
		}
		for _, dir := range []string{a, b} {
			if _, err := os.Stat(filepath.Join(dir, "mod.lock.kg")); !os.IsNotExist(err) {
				t.Fatalf("%v wrote a lock into %s: %v", args, dir, err)
			}
		}
	}
}
