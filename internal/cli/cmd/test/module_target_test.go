package test_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/cli/clitest"
	"kigumi/internal/devkit/hosttool"
)

func writeTestTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, src := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// `test ./widgets` runs only tests declared in the widgets package, not a
// failing test in a sibling package.
func TestTestPackageDirectorySelectsOnlyThatPackage(t *testing.T) {
	t.Setenv("KIGUMI_PKG_CACHE", t.TempDir())
	root := t.TempDir()
	writeTestTree(t, root, map[string]string{
		"mod.kg":                  "Module {\n    name: \"example.com/app\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n",
		"widgets/a.kg":            "pub fn a() -> Int {\n    1\n}\n",
		"widgets/b.kg":            "pub fn b() -> Int {\n    2\n}\n",
		"widgets/widgets_test.kg": "test \"widgets only\" {\n}\n",
		"other/other_test.kg":     "import test from std/test\n\ntest \"other only\" {\n    fail test.failure(\"must not run\")\n}\n",
	})
	std, _ := filepath.Abs("../../../../std")
	t.Chdir(root)
	run := func(t *testing.T, args ...string) (int, string, string) {
		t.Helper()
		return clitest.Execute(t, append([]string{"--std", std, "test"}, args...)...)
	}
	code, out, errOut := run(t, "./widgets")
	if code != 0 || !strings.Contains(out, `"widgets only"`) || strings.Contains(out, "other only") {
		t.Fatalf("test ./widgets = exit %d\nstdout:\n%s\nstderr:\n%s", code, out, errOut)
	}
	if _, _, ok := hosttool.CCompiler(exec.LookPath); ok {
		t.Run("native", func(t *testing.T) {
			code, out, errOut := run(t, "--native", "./widgets")
			if code != 0 || !strings.Contains(out, `"widgets only"`) || strings.Contains(out, "other only") {
				t.Fatalf("test --native ./widgets = exit %d\nstdout:\n%s\nstderr:\n%s", code, out, errOut)
			}
		})
	}
}

// Whole-module `test .` treats an executable main.kg package as an entry, so
// its print is accepted while library print stays E100.
func TestTestWholeModuleExecutableMainKgPackage(t *testing.T) {
	t.Setenv("KIGUMI_PKG_CACHE", t.TempDir())
	root := t.TempDir()
	writeTestTree(t, root, map[string]string{
		"mod.kg":               "Module {\n    name: \"example.com/whole\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n",
		"lib/lib.kg":           "pub fn value() -> Int {\n    1\n}\n",
		"examples/x/main.kg":   "import os from std/os\n\nfn main(host: os.Host) {\n    _ = host\n    print(\"ok\")\n}\n",
		"examples/x/x_test.kg": "test \"x test\" {\n}\n",
	})
	std, _ := filepath.Abs("../../../../std")
	t.Chdir(root)
	if code, out, errOut := clitest.Execute(t, "--std", std, "test", "."); code != 0 || !strings.Contains(out, `"x test"`) {
		t.Fatalf("test . = exit %d\nstdout:\n%s\nstderr:\n%s", code, out, errOut)
	}
	writeTestTree(t, root, map[string]string{
		"lib/lib.kg": "pub fn noisy() {\n    print(\"no\")\n}\n",
	})
	code, _, errOut := clitest.Execute(t, "--std", std, "test", ".")
	if code != 1 || !strings.Contains(errOut, "E100") || !strings.Contains(errOut, "lib/lib.kg") {
		t.Fatalf("test . with library print = exit %d, stderr %q; want E100", code, errOut)
	}
}
