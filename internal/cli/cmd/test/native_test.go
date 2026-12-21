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
		{"failing", nativeSrc, 1, []string{`ok   "alpha"`, `FAIL "beta"`, "FAIL: 1 passed, 1 failed, 0 skipped", `failed tests::"beta"`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			os.WriteFile(filepath.Join(dir, "mod.kg"), clitest.Manifest("tests", ""), 0o644)
			os.WriteFile(filepath.Join(dir, "main.kg"), []byte(tc.src), 0o644)
			target := filepath.Join(dir, "main.kg")

			var outs [2]string
			for i, args := range [][]string{{"--std", std, "test", target}, {"--std", std, "test", "--native", target}} {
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

func TestTestPrintInBlocksAndTestFilesMatchesVMAndNative(t *testing.T) {
	if _, _, ok := hosttool.CCompiler(exec.LookPath); !ok {
		t.Skip("no C toolchain (zig or clang) on PATH")
	}
	std, _ := filepath.Abs("../../../../std")
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "mod.kg"), clitest.Manifest("tests", ""), 0o644)
	os.WriteFile(filepath.Join(dir, "main.kg"), []byte(`import test from std/test

pub fn helper() -> Int {
    7
}

test "body prints" {
    print("body line 1")
    eprint("body err")
    print("body line 2")
    if helper() != 7 {
        fail test.failure("bad helper")
    }
}
`), 0o644)
	os.WriteFile(filepath.Join(dir, "main_test.kg"), []byte(`fn testHelper(s: String) {
    print("helper ${s}")
}

test "helper prints" {
    testHelper("one")
    testHelper("two")
}
`), 0o644)
	target := filepath.Join(dir, "main.kg")

	type runResult struct{ out, errOut string }
	var runs [2]runResult
	for i, args := range [][]string{{"--std", std, "test", target}, {"--std", std, "test", "--native", target}} {
		code, out, errOut := clitest.Execute(t, args...)
		if code != 0 {
			t.Fatalf("%v: exit %d\nstdout %q\nstderr %q", args, code, out, errOut)
		}
		runs[i] = runResult{out, errOut}
		for _, want := range []string{`ok   "body prints"`, `ok   "helper prints"`, "ok: 2 passed, 0 failed, 0 skipped", "body line 1\n", "body line 2\n", "helper one\n", "helper two\n"} {
			if !strings.Contains(out, want) {
				t.Errorf("%v: stdout lacks %q:\n%s", args, want, out)
			}
		}
		if !strings.Contains(errOut, "body err\n") {
			t.Errorf("%v: stderr lacks the eprint output:\n%s", args, errOut)
		}
	}
	if runs[0] != runs[1] {
		t.Errorf("native output differs from the VM:\nvm: %+v\nnative: %+v", runs[0], runs[1])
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

const nativeOnlySrc = `import test from std/test

extern(C) {
    fn abs(x: i32) -> i32
}

test "pure" {
}

test "libc abs" {
    if unsafe { abs(-3) } != 3 {
        fail test.failure("abs")
    }
}
`

// A test that reaches C is skipped on the VM, not failed, and a run with only such skips exits 0; --native runs it.
func TestTestSkipsNativeOnlyOnTheVM(t *testing.T) {
	std, _ := filepath.Abs("../../../../std")
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "mod.kg"), clitest.Manifest("tests", ""), 0o644)
	os.WriteFile(filepath.Join(dir, "main.kg"), []byte(nativeOnlySrc), 0o644)
	for _, tc := range []struct {
		name  string
		args  []string
		wants []string
	}{
		{"vm", []string{"--std", std, "test", dir}, []string{`ok   "pure"`, `SKIP "libc abs" (native-only; run with --native)`, "ok: 1 passed, 0 failed, 0 skipped, 1 native-only"}},
		{"native", []string{"--std", std, "test", "--native", dir}, []string{`ok   "pure"`, `ok   "libc abs"`, "ok: 2 passed, 0 failed, 0 skipped"}},
		{"json", []string{"--std", std, "test", "--json", dir}, []string{`"type":"testSkip"`, `"message":"native-only; run with --native"`, `"nativeOnly":1`, `"failed":0`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, out, errOut := clitest.Execute(t, tc.args...)
			if code != 0 {
				t.Fatalf("exit %d, want 0\nstdout %q\nstderr %q", code, out, errOut)
			}
			for _, want := range tc.wants {
				if !strings.Contains(out, want) {
					t.Errorf("stdout lacks %q:\n%s", want, out)
				}
			}
		})
	}
}
