package module_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/toolchain/module"
)

// The record writer must emit Kigumi string literals, not Go's %q. A `$`
// followed by `{` would otherwise be read back as interpolation, and Go's
// \xNN / \uXXXX escapes are not valid Kigumi escapes at all.
func TestRecordWriterRoundTripsKigumiStrings(t *testing.T) {
	url := "file:///tmp/re${x}po/ünïcode\\path\"quoted"
	want := url

	t.Run("manifest", func(t *testing.T) {
		root := t.TempDir()
		if err := module.WriteManifest(root, "example.com/app"); err != nil {
			t.Fatal(err)
		}
		r := module.Require{Name: "example.com/dep", Version: "v1.0.0", URL: url}
		if err := module.AppendRequire(root, r); err != nil {
			t.Fatal(err)
		}
		src, err := os.ReadFile(filepath.Join(root, module.ManifestName))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(src), `\$`) {
			t.Fatalf("writer must escape $ so the reader does not interpolate:\n%s", src)
		}
		if strings.Contains(string(src), `\x`) || strings.Contains(string(src), `\u00`) {
			t.Fatalf("writer emitted a Go-only escape:\n%s", src)
		}
		mf, ok, err := module.ReadModFile(root)
		if err != nil || !ok {
			t.Fatalf("read manifest: %v %v", ok, err)
		}
		if len(mf.Requires) != 1 || mf.Requires[0].URL != want {
			t.Fatalf("url = %q, want %q", mf.Requires[0].URL, want)
		}
	})

	t.Run("lock", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), module.LockName)
		entries := map[string]module.LockEntry{
			"example.com/dep": {
				Name:    "example.com/dep",
				Version: "v1.0.0",
				Commit:  lockCommit('a'),
				Hash:    lockDigest('b'),
				URL:     url,
			},
		}
		state, err := module.SelectedLockState(lockDigest('1'), entries)
		if err != nil {
			t.Fatal(err)
		}
		if err := module.WriteLockStateFile(path, state); err != nil {
			t.Fatal(err)
		}
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(src), `\$`) {
			t.Fatalf("lock writer must escape $:\n%s", src)
		}
		got, err := module.ReadLockFile(path)
		if err != nil {
			t.Fatalf("read back lock: %v", err)
		}
		if got.Entries["example.com/dep"].URL != want {
			t.Fatalf("url = %q, want %q", got.Entries["example.com/dep"].URL, want)
		}
	})
}
