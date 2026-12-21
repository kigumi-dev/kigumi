package build_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"kigumi/internal/cli/clitest"
	"kigumi/internal/devkit/hosttool"
)

// A module root is declared by mod.kg alone: directories with a cmd/ child in
// between still belong to that module, and both directory spellings build.
func TestBuildManifestOnlyModuleRoot(t *testing.T) {
	if _, _, ok := hosttool.CCompiler(exec.LookPath); !ok {
		t.Skip("no C toolchain (zig or clang) on PATH")
	}
	t.Setenv("KIGUMI_PKG_CACHE", t.TempDir())
	root := t.TempDir()
	write := func(rel, src string) {
		t.Helper()
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("mod.kg", "Module {\n    name: \"example.com/m\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n")
	write("lib.kg", "pub fn n() -> Int {\n    1\n}\n")
	write("examples/counter/cmd/counter/main.kg", "import m from example.com/m\nprint(\"${m.n()}\")\n")
	std, _ := filepath.Abs("../../../../std")
	t.Chdir(root)
	for _, target := range []string{"./examples/counter", "./examples/counter/cmd/counter"} {
		out := filepath.Join(t.TempDir(), "counter")
		code, _, errOut := clitest.Execute(t, "--std", std, "build", "-o", out, target)
		if code != 0 {
			t.Fatalf("build %s = exit %d\n%s", target, code, errOut)
		}
		got, err := exec.Command(out).CombinedOutput()
		if err != nil || string(got) != "1\n" {
			t.Fatalf("run %s = %q, %v; want 1", target, got, err)
		}
	}
	if code, _, errOut := clitest.Execute(t, "--std", std, "check", "."); code != 0 || errOut != "" {
		t.Fatalf("check . = exit %d, stderr %q; want the module including examples/counter clean", code, errOut)
	}
}
