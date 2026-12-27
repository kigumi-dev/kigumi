package check_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/cli/clitest"
)

func writeTree(t *testing.T, root string, files map[string]string) {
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

// `kigumi check ./util` inside a module must keep that module: a multi-file
// subpackage with no main.kg is not a manifest-less root, so its import of a
// sibling package stays resolvable. The module root target is unchanged.
func TestCheckInternalSubpackageKeepsModule(t *testing.T) {
	t.Setenv("KIGUMI_PKG_CACHE", t.TempDir())
	root := t.TempDir()
	write := func(rel, src string) {
		t.Helper()
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("mod.kg", "Module {\n    name: \"example.com/app\"\n}\nToolchain {\n    kigumi: Kigumi {\n        version: \">=0.1\"\n    }\n}\n")
	write("other/other.kg", "pub fn other() -> Int {\n    1\n}\n")
	write("util/a.kg", "import {other} from example.com/app/other\n\npub fn a() -> Int {\n    other()\n}\n")
	write("util/b.kg", "pub fn b() -> Int {\n    2\n}\n")

	std := stdRoot(t)
	t.Chdir(root)
	for _, target := range []string{".", "./util"} {
		code, _, errOut := clitest.Execute(t, "--std", std, "check", target)
		if code != 0 || errOut != "" {
			t.Errorf("check %s = exit %d, stderr %q; want a clean module check", target, code, errOut)
		}
	}
}

// A directory with a cmd/ child is an ordinary package below the nearest
// mod.kg, so `check .` reports its diagnostics instead of skipping it.
func TestCheckWholeModuleIncludesSubdirWithCmd(t *testing.T) {
	t.Setenv("KIGUMI_PKG_CACHE", t.TempDir())
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"mod.kg":                               "Module {\n    name: \"example.com/counter\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n",
		"lib.kg":                               "pub fn n() -> Int {\n    1\n}\n",
		"examples/counter/cmd/counter/main.kg": "import m from example.com/counter\n\nlet bad: String = m.n()\nprint(\"${bad}\")\n",
	})
	std := stdRoot(t)
	t.Chdir(root)
	code, _, errOut := clitest.Execute(t, "--std", std, "check", ".")
	if code != 1 || !strings.Contains(errOut, "examples/counter/cmd/counter/main.kg") {
		t.Fatalf("check . = exit %d, stderr %q; want the examples/counter package checked", code, errOut)
	}
}

// A single-module executable package (main.kg with fn main) is checked as an
// entry in whole-module checks, while a library package's print stays E100.
func TestCheckWholeModuleAllowsExecutableMainKgPackage(t *testing.T) {
	t.Setenv("KIGUMI_PKG_CACHE", t.TempDir())
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"mod.kg":             "Module {\n    name: \"example.com/whole\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n",
		"lib/lib.kg":         "pub fn value() -> Int {\n    1\n}\n",
		"examples/x/main.kg": "import os from std/os\nimport {value} from example.com/whole/lib\n\nfn main(host: os.Host) {\n    _ = host\n    print(\"${value()}\")\n}\n",
	})
	std := stdRoot(t)
	t.Chdir(root)
	if code, _, errOut := clitest.Execute(t, "--std", std, "check", "."); code != 0 || errOut != "" {
		t.Fatalf("check . = exit %d, stderr %q; want executable package accepted", code, errOut)
	}
	writeTree(t, root, map[string]string{
		"lib/lib.kg": "pub fn noisy() {\n    print(\"no\")\n}\n",
	})
	code, _, errOut := clitest.Execute(t, "--std", std, "check", ".")
	if code != 1 || !strings.Contains(errOut, "E100") || !strings.Contains(errOut, "lib/lib.kg") {
		t.Fatalf("library print check = exit %d, stderr %q; want E100 in lib/lib.kg", code, errOut)
	}
}

// `check ./widgets` targets the widgets package only, not every package in
// the module.
func TestCheckPackageDirectorySelectsOnlyThatPackage(t *testing.T) {
	t.Setenv("KIGUMI_PKG_CACHE", t.TempDir())
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"mod.kg":         "Module {\n    name: \"example.com/app\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n",
		"widgets/a.kg":   "pub fn a() -> Int {\n    1\n}\n",
		"widgets/b.kg":   "pub fn b() -> Int {\n    2\n}\n",
		"other/other.kg": "pub fn broken() -> Int {\n    \"wrong\"\n}\n",
	})
	std := stdRoot(t)
	t.Chdir(root)
	if code, _, errOut := clitest.Execute(t, "--std", std, "check", "./widgets"); code != 0 || errOut != "" {
		t.Fatalf("check ./widgets = exit %d, stderr %q; want only widgets checked", code, errOut)
	}
	if code, _, errOut := clitest.Execute(t, "--std", std, "check", "."); code != 1 || !strings.Contains(errOut, "other/other.kg") {
		t.Fatalf("check . = exit %d, stderr %q; want other package checked", code, errOut)
	}
}

func TestCheckTypechecksTestFiles(t *testing.T) {
	t.Setenv("KIGUMI_PKG_CACHE", t.TempDir())
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"mod.kg":         "Module {\n    name: \"example.com/app\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n",
		"main.kg":        "fn main() {}\n",
		"broken_test.kg": "fn broken() {\n    let n: Int = \"s\"\n}\n",
	})
	std := stdRoot(t)
	for _, args := range [][]string{{"check", root}, {"check", "--format", "json", root}} {
		code, out, errOut := clitest.Execute(t, append([]string{"--std", std}, args...)...)
		if code != 1 || !strings.Contains(out+errOut, "broken_test.kg") || !strings.Contains(out+errOut, "E400") {
			t.Fatalf("%v = exit %d, stdout %q, stderr %q; want E400 in broken_test.kg", args, code, out, errOut)
		}
	}
}

func TestCheckCrossTargetKeepsHostLinkIdentity(t *testing.T) {
	t.Setenv("KIGUMI_PKG_CACHE", t.TempDir())
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"mod.kg":  "Module {\n    name: \"example.com/app\"\n}\nToolchain {\n    kigumi: Kigumi {\n        version: \">=0.1\"\n    }\n}\nLink {\n    library: \"m\"\n}\n",
		"main.kg": "print 1\n",
	})
	std := stdRoot(t)
	t.Chdir(root)
	for _, target := range []string{"aarch64-linux", "x86_64-windows-gnu", "aarch64-linux-android26"} {
		code, _, errOut := clitest.Execute(t, "--std", std, "check", "--target", target, ".")
		if strings.Contains(errOut, "release-native-link-identity") {
			t.Errorf("%s: unexpected link identity report (code %d): %s", target, code, errOut)
		}
	}
}

func TestCheckRefusesStdAsPlainModule(t *testing.T) {
	std := stdRoot(t)
	for _, target := range []string{std, filepath.Join(std, "prelude")} {
		for _, extra := range [][]string{nil, {"--format", "json"}} {
			args := append([]string{"--std", std, "check"}, extra...)
			code, _, errOut := clitest.Execute(t, append(args, target)...)
			if code != 2 || !strings.Contains(errOut, "std is checked through the programs that import it") || strings.Count(errOut, "\n") > 3 {
				t.Errorf("check %s %v = exit %d, stderr %q; want one refusal with exit 2", target, extra, code, errOut)
			}
		}
	}
}
