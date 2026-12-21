package mod_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"kigumi/internal/cli/clitest"
)

func TestModJSONReportsStdoutWriteError(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("/dev/full is a Linux device")
	}
	if _, err := os.Stat("/dev/full"); err != nil {
		t.Skipf("/dev/full is unavailable: %v", err)
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "mod.kg"), clitest.Manifest("app", ""), 0o644); err != nil {
		t.Fatal(err)
	}
	full, err := os.OpenFile("/dev/full", os.O_WRONLY, 0)
	if err != nil {
		t.Skipf("cannot open /dev/full: %v", err)
	}
	defer full.Close()
	code, _ := clitest.ExecuteOn(t, full, "mod", "-C", root, "json")
	if code == 0 {
		t.Fatal("mod json succeeded when stdout could not be written")
	}
}

func TestModJSONAndVendorHonorLocalPolicy(t *testing.T) {
	w := newWorld(t)
	w.write(filepath.Join(w.app, "mod.kg"), string(clitest.Manifest("app", "")))
	badLocal := "Replace {\n    name: \"Example.com/Dep\"\n    path: \"../loc\"\n}\n"
	w.write(filepath.Join(w.app, "mod.local.kg"), badLocal)

	if code, _, e := w.kigumi("mod", "json", "-C", w.app); code == 0 || !strings.Contains(e, "not canonical") {
		t.Fatalf("mod json with malformed local: exit %d stderr %q", code, e)
	}
	if code, _, e := w.kigumi("mod", "vendor", "-C", w.app); code == 0 || !strings.Contains(e, "not canonical") {
		t.Fatalf("mod vendor with malformed local: exit %d stderr %q", code, e)
	}
	for _, tc := range []struct {
		name  string
		args  []string
		env   string
		local bool
	}{
		{"json-flag", []string{"mod", "json", "--no-local", "-C", w.app}, "flag", true},
		{"json-env", []string{"mod", "json", "-C", w.app}, "off", true},
		{"vendor-flag", []string{"mod", "vendor", "--no-local", "-C", w.app}, "flag", false},
		{"vendor-env", []string{"mod", "vendor", "-C", w.app}, "off", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.env == "off" {
				t.Setenv("KIGUMI_LOCAL", "off")
			}
			code, out, e := w.kigumi(tc.args...)
			if code != 0 {
				t.Fatalf("exit %d stdout %q stderr %q", code, out, e)
			}
			if tc.local {
				var doc struct {
					Local map[string]string `json:"local"`
				}
				if err := json.Unmarshal([]byte(out), &doc); err != nil {
					t.Fatalf("json: %v\n%s", err, out)
				}
				if len(doc.Local) != 0 {
					t.Fatalf("local overrides not ignored: %+v", doc.Local)
				}
			}
		})
	}

	w.repo("dep", map[string][2]string{"v1.0.0": {"", "1"}})
	w.write(filepath.Join(w.app, "mod.kg"), string(clitest.Manifest("app", w.require("dep", "v1.0.0"))))
	w.write(filepath.Join(w.root, "loc", "mod.kg"), string(clitest.Manifest("example.com/dep", "")))
	w.write(filepath.Join(w.app, "mod.local.kg"), "Replace {\n    name: \"example.com/dep\"\n    path: \"../loc\"\n}\n")
	if code, _, e := w.kigumi("get", "--no-local", w.app); code != 0 {
		t.Fatalf("get --no-local: %s", e)
	}
	if code, _, e := w.kigumi("mod", "vendor", "--no-local", "-C", w.app); code != 0 {
		t.Fatalf("vendor --no-local with valid Replace: %s", e)
	}
	if _, err := os.Stat(filepath.Join(w.app, "vendor", "example.com", "dep", "mod.kg")); err != nil {
		t.Fatalf("vendored released dependency missing: %v", err)
	}
	if err := os.RemoveAll(filepath.Join(w.app, "vendor")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KIGUMI_LOCAL", "off")
	if code, _, e := w.kigumi("mod", "vendor", "-C", w.app); code != 0 {
		t.Fatalf("vendor with KIGUMI_LOCAL=off and valid Replace: %s", e)
	}
}
