package fmt_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/cli/clitest"
)

// fmt reports each failing file itself and then exits, so it must prefix its
// errors the way exit.Execute renders the ones it returns.
func TestFmtErrorsUseSharedPrefix(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "nope.kg")
	code, _, errOut := clitest.Execute(t, "fmt", missing)
	if code != 1 {
		t.Fatalf("exit %d, want 1 (stderr %q)", code, errOut)
	}
	if !strings.HasPrefix(errOut, "error: ") {
		t.Errorf("stderr should start with the error: prefix, got %q", errOut)
	}
}

func TestFmtReportsStdoutWriteError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "format.kg")
	if err := os.WriteFile(path, []byte("fn a()   {\n1\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	full, err := os.OpenFile("/dev/full", os.O_WRONLY, 0)
	if err != nil {
		t.Skipf("no /dev/full: %v", err)
	}
	defer full.Close()
	code, errOut := clitest.ExecuteOn(t, full, "fmt", path)
	if code != 1 {
		t.Fatalf("exit = %d, want 1 (stderr %q)", code, errOut)
	}
	if !strings.HasPrefix(errOut, "error: ") || !strings.Contains(errOut, "write") {
		t.Errorf("stderr should report the write failure through the shared error prefix, got %q", errOut)
	}
}
