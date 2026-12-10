package test_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"kigumi/internal/cli/clitest"
	"kigumi/internal/devkit/hosttool"
)

// A host.exit is attributed to the line it aborts at on the VM and to the test declaration natively.
var siteLine = regexp.MustCompile(`(?m) \(main\.kg:\d+\)$`)

const nativeSrc = `import test from std/test

test "alpha" {
    print "from alpha"
}

test "beta" {
    if 1 != 2 {
        fail test.failure("boom")
    }
}
`

func TestTestNativeMatchesTheVM(t *testing.T) {
	if _, _, ok := hosttool.CCompiler(exec.LookPath); !ok {
		t.Skip("no C toolchain (zig or clang) on PATH")
	}
	std, _ := filepath.Abs("../../../../std")
	for _, tc := range []struct {
		name, src string
		code      int
		wants     []string
	}{
		{"passing", strings.Replace(nativeSrc, "1 != 2", "1 != 1", 1), 0, []string{`ok   "alpha"`, `ok   "beta"`, "ok: 2 passed, 0 failed, 0 skipped"}},
		{"exit zero in a test", "test \"leaves\" {\n    host.exit(0)\n}\n", 1, []string{`FAIL "leaves"`}},
		{"failing", nativeSrc, 1, []string{`ok   "alpha"`, `FAIL "beta"`, "FAIL: 1 passed, 1 failed, 0 skipped", `failed main::"beta"`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			os.WriteFile(filepath.Join(dir, "main.kg"), []byte(tc.src), 0o644)
			var outs [2]string
			for i, args := range [][]string{{"--std", std, "test", dir}, {"--std", std, "test", "--native", dir}} {
				code, out, errOut := clitest.Execute(t, args...)
				if code != tc.code {
					t.Fatalf("%v: exit %d, want %d\nstdout %q\nstderr %q", args, code, tc.code, out, errOut)
				}
				for _, want := range tc.wants {
					if !strings.Contains(out, want) {
						t.Errorf("%v: stdout lacks %q:\n%s", args, want, out)
					}
				}
				outs[i] = out
			}
			if siteLine.ReplaceAllString(outs[0], "") != siteLine.ReplaceAllString(outs[1], "") {
				t.Errorf("native output differs from the VM:\nvm:\n%s\nnative:\n%s", outs[0], outs[1])
			}
		})
	}
}

func TestTestNativeRejectsAForeignTarget(t *testing.T) {
	std, _ := filepath.Abs("../../../../std")
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "main.kg"), []byte("test \"alpha\" {\n}\n"), 0o644)
	code, _, errOut := clitest.Execute(t, "--std", std, "--target", "aarch64-linux-musl", "test", "--native", dir)
	if code == 0 || !strings.Contains(errOut, "--native runs the tests on this machine") {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
}
