package parse_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/cli/clitest"
)

func TestHelp(t *testing.T) {
	code, out, errOut := clitest.Execute(t, "parse", "--help")
	if code != 0 || errOut != "" {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	clitest.Golden(t, "help.golden", out)
}

func TestDumpsTree(t *testing.T) {
	code, out, errOut := clitest.Execute(t, "parse", "../../../../examples/tour/main.kg")
	if code != 0 || errOut != "" {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	clitest.Golden(t, "tour.golden", out)
}

func TestWarningOnlySourceExitsZero(t *testing.T) {
	path := filepath.Join(t.TempDir(), "warn.kg")
	if err := os.WriteFile(path, []byte("pub pub fn duplicate() -> Void {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, _, errOut := clitest.Execute(t, "parse", path)
	if code != 0 {
		t.Fatalf("warning-only parse exit = %d, stderr %q", code, errOut)
	}
	if !strings.Contains(errOut, "W201") {
		t.Fatalf("warning was not reported: %q", errOut)
	}
}

func TestParseErrorExitsNonZero(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.kg")
	if err := os.WriteFile(path, []byte("fn broken( -> Void {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, _, errOut := clitest.Execute(t, "parse", path)
	if code == 0 || errOut == "" {
		t.Fatalf("broken parse exit = %d, stderr %q", code, errOut)
	}
}
