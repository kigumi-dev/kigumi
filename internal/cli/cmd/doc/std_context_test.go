package doc_test

import (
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
