package test_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"kigumi/internal/cli/clitest"
	"kigumi/internal/devkit/hosttool"
)

const stdinTestSrc = `import test from std/test

test "reads stdin" {
    test.expectEq(host.stdin().readAll()?, "payload\n")?
}
`

func TestTestNativeReadsCLIStdin(t *testing.T) {
	std, _ := filepath.Abs("../../../../std")
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "mod.kg"), clitest.Manifest("stdin", ""), 0o644)
	os.WriteFile(filepath.Join(dir, "main.kg"), []byte(stdinTestSrc), 0o644)
	target := filepath.Join(dir, "main.kg")
	if _, _, ok := hosttool.CCompiler(exec.LookPath); !ok {
		t.Skip("no C toolchain (zig or clang) on PATH")
	}
	for _, args := range [][]string{
		{"--std", std, "test", target},
		{"--std", std, "test", "--native", target},
	} {
		code, out, errOut := clitest.ExecuteInput(t, strings.NewReader("payload\n"), args...)
		if code != 0 || !strings.Contains(out, `ok   "reads stdin"`) {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", args, code, out, errOut)
		}
	}
}

func TestTestHelpDescribesNativeBuildFailures(t *testing.T) {
	code, out, errOut := clitest.Execute(t, "test", "--help")
	if code != 0 {
		t.Fatalf("test --help: exit %d, stderr %q", code, errOut)
	}
	if strings.Contains(out, "cannot lower is reported as skipped") || !strings.Contains(out, "reported as BUILD and counted failed") {
		t.Errorf("test --help does not describe native build failures:\n%s", out)
	}
}

func TestTestFailsWhenOutputCannotBeWritten(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("/dev/full is a Linux device")
	}
	full, err := os.OpenFile("/dev/full", os.O_WRONLY, 0)
	if err != nil {
		t.Skipf("/dev/full is unavailable: %v", err)
	}
	defer full.Close()
	std, _ := filepath.Abs("../../../../std")
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "mod.kg"), clitest.Manifest("output", ""), 0o444)
	os.WriteFile(filepath.Join(dir, "main.kg"), []byte(`import test from std/test

test "writes" {
    print "hello"
}
`), 0o644)
	modes := [][]string{
		{"--std", std, "test", dir},
		{"--std", std, "test", "--list", dir},
		{"--std", std, "test", "--json", dir},
		{"--std", std, "test", "--list", "--json", dir},
	}
	if _, _, ok := hosttool.CCompiler(exec.LookPath); ok {
		modes = append(modes, []string{"--std", std, "test", "--native", "--json", dir})
	}
	for _, args := range modes {
		code, errOut := clitest.ExecuteOn(t, full, args...)
		if code == 0 {
			t.Errorf("%v: exit 0 when stdout writes fail, stderr %q", args, errOut)
		}
	}
}
