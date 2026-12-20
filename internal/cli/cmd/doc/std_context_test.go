package doc_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kigumi/internal/cli/clitest"
)

func TestDocStdCleansTemporaryContext(t *testing.T) {
	std, _ := filepath.Abs("../../../../std")
	broken := t.TempDir()
	clitest.WriteFiles(t, broken, map[string]string{"prelude/prelude.kg": "pub fn broken(\n"}, time.Now())
	for _, tc := range []struct {
		name, std string
		code      int
	}{
		{"success", std, 0},
		{"parse-error", broken, 1},
		{"load-error", filepath.Join(t.TempDir(), "missing"), 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tmp := t.TempDir()
			t.Setenv("TMPDIR", tmp)
			code, _, errOut := clitest.Execute(t, "--std", tc.std, "doc", "std")
			if code != tc.code {
				t.Fatalf("doc std: exit %d, want %d; stderr %q", code, tc.code, errOut)
			}
			left, err := filepath.Glob(filepath.Join(tmp, "kigumi-doc-*"))
			if err != nil || len(left) != 0 {
				t.Fatalf("temporary documentation context remains: %v, %v", left, err)
			}
		})
	}
}

func TestDocStdHTMLMountedAtDocsStd(t *testing.T) {
	std, _ := filepath.Abs("../../../../std")
	outDir := t.TempDir()
	code, _, errOut := clitest.Execute(t, "--std", std, "doc", "--html", "-o", outDir, "std")
	if code != 0 {
		t.Fatalf("doc std --html: exit %d, stderr %q", code, errOut)
	}
	for _, name := range []string{"index.html", "docs/index.html", "docs/std/index.html", "docs/std/tee/sgx.html"} {
		if _, err := os.Stat(filepath.Join(outDir, filepath.FromSlash(name))); err != nil {
			t.Errorf("missing %s: %v", name, err)
		}
	}
	page, err := os.ReadFile(filepath.Join(outDir, "docs", "std", "tee", "sgx.html"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`href="sgx.html" title="std/tee/sgx"`,
		`href="https://github.com/kigumi-dev/kigumi/blob/master/std/tee/sgx/appraise.kg#L3"`,
		`<aside class="toc" aria-label="On this page">`,
	} {
		if !strings.Contains(string(page), want) {
			t.Errorf("sgx page missing %q", want)
		}
	}
	if strings.Contains(string(page), `href="../../std/tee/sgx.html"`) {
		t.Errorf("sgx page kept the old root-level package link")
	}
}

func TestDocStdChecksSelectedTarget(t *testing.T) {
	std, _ := filepath.Abs("../../../../std")
	for _, target := range []string{"x86_64-linux-musl", "x86_64-windows-gnu"} {
		t.Run(target, func(t *testing.T) {
			code, out, errOut := clitest.Execute(t, "--std", std, "--target", target, "doc", "--check-snippets", "std")
			if code != 0 || !strings.Contains(out, "# std/os\n") || !strings.Contains(errOut, "checked 5 documentation snippets") {
				t.Fatalf("doc std: exit %d, stderr %q", code, errOut)
			}
		})
	}
}
